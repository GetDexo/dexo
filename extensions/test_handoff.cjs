const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const tick = () => new Promise((resolve) => setTimeout(resolve, 10));
const item = { id: 7, state: "in_progress", danger: "safe", url: "https://example.com/archive.zip" };
const queued = { ok: true, job_id: "abc123abc123", state: "queued" };

function chromiumFixture({ enabled = true, reply = queued, granted = true, apiAvailable = true, afterState = "in_progress", nativeError = "", theme = "system" } = {}) {
  const calls = { native: [], canceled: [], badges: [], icons: [] };
  const state = { autoHandoff: enabled, recentJobs: [], theme };
  let onCreated;
  let menuClick;
  let onAdded;
  let onStorageChanged;
  let searches = 0;
  const chrome = {
    runtime: { onInstalled: { addListener() {} }, sendNativeMessage(_host, request, callback) {
      calls.native.push(request);
      if (nativeError) chrome.runtime.lastError = { message: nativeError };
      callback(nativeError ? undefined : reply);
      delete chrome.runtime.lastError;
    } },
    contextMenus: { create() {}, onClicked: { addListener(listener) { menuClick = listener; } } },
    action: { setBadgeText(value) { calls.badges.push(value.text); }, setBadgeBackgroundColor() {}, setTitle() {}, setIcon(value) { calls.icons.push(value.path); } },
    storage: { local: {
      get(defaults, callback) { callback({ ...defaults, ...state }); },
      set(value) { Object.assign(state, value); },
    }, onChanged: { addListener(listener) { onStorageChanged = listener; } } },
    permissions: { contains(_query, callback) { callback(granted); }, onAdded: { addListener(listener) { onAdded = listener; } } },
    downloads: apiAvailable ? {
      onCreated: { hasListener(listener) { return onCreated === listener; }, addListener(listener) { onCreated = listener; }, fire(candidate) { onCreated(candidate); } },
      search(_query, callback) { searches++; callback([{ state: searches > 1 ? afterState : "in_progress", danger: "safe" }]); },
      cancel(id, callback) { calls.canceled.push(id); callback(); },
    } : undefined,
  };
  const source = fs.readFileSync(path.join(__dirname, "chromium/background.js"), "utf8");
  vm.runInNewContext(source, { chrome, URL });
  return { calls, state, onCreated: (candidate) => onCreated(candidate), menuClick: (info) => menuClick(info, { id: 1 }), onAdded, onStorageChanged, chrome };
}

function firefoxFixture({ enabled = true, reply = queued, granted = true, apiAvailable = true, afterState = "in_progress", nativeError = "", theme = "system" } = {}) {
  const calls = { native: [], canceled: [], badges: [], icons: [] };
  const state = { autoHandoff: enabled, recentJobs: [], theme };
  let onCreated;
  let menuClick;
  let onAdded;
  let onStorageChanged;
  let searches = 0;
  const browser = {
    runtime: { onInstalled: { addListener() {} }, async sendNativeMessage(_host, request) {
      calls.native.push(request);
      if (nativeError) throw new Error(nativeError);
      return reply;
    } },
    contextMenus: { create() {}, onClicked: { addListener(listener) { menuClick = listener; } } },
    action: { async setBadgeText(value) { calls.badges.push(value.text); }, async setBadgeBackgroundColor() {}, async setTitle() {}, async setIcon(value) { calls.icons.push(value.path); } },
    storage: { local: {
      async get(defaults) { return { ...defaults, ...state }; },
      async set(value) { Object.assign(state, value); },
    }, onChanged: { addListener(listener) { onStorageChanged = listener; } } },
    permissions: { async contains() { return granted; }, onAdded: { addListener(listener) { onAdded = listener; } } },
    downloads: apiAvailable ? {
      onCreated: { hasListener(listener) { return onCreated === listener; }, addListener(listener) { onCreated = listener; }, fire(candidate) { onCreated(candidate); } },
      async search() { searches++; return [{ state: searches > 1 ? afterState : "in_progress", danger: "safe" }]; },
      async cancel(id) { calls.canceled.push(id); },
    } : undefined,
  };
  const source = fs.readFileSync(path.join(__dirname, "firefox/background.js"), "utf8");
  vm.runInNewContext(source, { browser, URL });
  return { calls, state, onCreated: (candidate) => onCreated(candidate), menuClick: (info) => menuClick(info, { id: 1 }), onAdded, onStorageChanged, browser };
}

for (const [name, fixture] of [["Chromium", chromiumFixture], ["Firefox", firefoxFixture]]) {
  test(`${name}: context-menu magnet enters the torrent queue`, async () => {
    const app = fixture({ enabled: false });
    const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567";
    app.menuClick({ menuItemId: "dexo-download-link", linkUrl: magnet });
    await tick();
    assert.equal(app.calls.native.length, 1);
    assert.equal(app.calls.native[0].type, "enqueue_torrent");
    assert.equal(app.calls.native[0].url, magnet);
    assert.equal(app.state.recentJobs[0].kind, "torrent");
    assert.deepEqual(app.calls.canceled, []);
  });

  test(`${name}: explicit FTP links enter the shared file queue`, async () => {
    for (const scheme of ["ftp", "ftps", "ftpes"]) {
      const app = fixture({ enabled: false });
      const url = `${scheme}://example.com/pub/archive.zip`;
      app.menuClick({ menuItemId: "dexo-download-link", linkUrl: url });
      await tick();
      assert.equal(app.calls.native.length, 1);
      assert.equal(app.calls.native[0].type, "enqueue");
      assert.equal(app.calls.native[0].url, url);
      assert.deepEqual(app.calls.canceled, []);
    }
  });

  test(`${name}: context-menu rejects unsupported links before native messaging`, async () => {
    const app = fixture({ enabled: false });
    for (const url of [
      "file:///private/data", "https://u:p@example.com/file", "https://@example.com/file",
      "http:////example.com/file", "https://example.com/file#part", "ftp://example.com/file?token=x",
      "magnet:?xt=urn:btih:xyz",
    ]) {
      app.menuClick({ menuItemId: "dexo-download-link", linkUrl: url });
      await tick();
      assert.equal(app.calls.native.length, 0, url);
      assert.equal(app.calls.badges.at(-1), "ERR", url);
    }
  });

  test(`${name}: context-menu requires a confirmed queued job before showing success`, async () => {
    for (const reply of [{ ok: true, state: "queued" }, { ok: true, job_id: "abc123abc123", state: "failed" }]) {
      const app = fixture({ enabled: false, reply });
      app.menuClick({ menuItemId: "dexo-download-link", linkUrl: item.url });
      await tick();
      assert.equal(app.calls.native.length, 1);
      assert.equal(app.calls.badges.at(-1), "ERR");
      assert.deepEqual(app.state.recentJobs, []);
    }
  });

  test(`${name}: saved appearance restores toolbar art and follows explicit changes`, async () => {
    const app = fixture({ theme: "dark" });
    await tick();
    assert.equal(app.calls.icons.at(-1)[32], "icons/dexo-32-dark.png");
    app.onStorageChanged({ theme: { oldValue: "dark", newValue: "light" } }, "local");
    assert.equal(app.calls.icons.at(-1)[32], "icons/dexo-32.png");
    app.onStorageChanged({ theme: { oldValue: "light", newValue: "dark" } }, "sync");
    assert.equal(app.calls.icons.at(-1)[32], "icons/dexo-32.png");
  });

  test(`${name}: default-off behavior leaves browser download alone`, async () => {
    const app = fixture({ enabled: false });
    app.onCreated(item);
    await tick();
    assert.equal(app.calls.native.length, 0);
    assert.equal(app.calls.canceled.length, 0);
  });

  test(`${name}: failed native handoff never cancels browser download`, async () => {
    const app = fixture({ reply: { ok: false, error: "service unavailable" } });
    app.onCreated(item);
    await tick();
    assert.equal(app.calls.native.length, 1);
    assert.equal(app.calls.canceled.length, 0);
    assert.equal(app.calls.badges.at(-1), "ERR");
  });

  test(`${name}: native host transport error leaves browser download running`, async () => {
    const app = fixture({ nativeError: "native host not found" });
    app.onCreated(item);
    await tick();
    assert.equal(app.calls.native.length, 1);
    assert.equal(app.calls.canceled.length, 0);
    assert.equal(app.calls.badges.at(-1), "ERR");
  });

  test(`${name}: malformed success reply leaves browser download running`, async () => {
    const app = fixture({ reply: { ok: true, state: "queued" } });
    app.onCreated(item);
    await tick();
    assert.equal(app.calls.native.length, 1);
    assert.equal(app.calls.canceled.length, 0);
    assert.equal(app.calls.badges.at(-1), "ERR");
  });

  test(`${name}: confirmed job cancels only the matching browser download`, async () => {
    const app = fixture();
    app.onCreated(item);
    await tick();
    assert.deepEqual(app.calls.canceled, [7]);
    assert.equal(app.calls.native[0].type, "enqueue");
    assert.deepEqual(Object.keys(app.calls.native[0]).sort(), ["type", "url"]);
    assert.equal(app.state.recentJobs[0].id, queued.job_id);
  });

  test(`${name}: completed browser download is not canceled after Dexo queues`, async () => {
    const app = fixture({ afterState: "complete" });
    app.onCreated(item);
    await tick();
    assert.equal(app.calls.native.length, 1);
    assert.equal(app.calls.canceled.length, 0);
  });

  test(`${name}: skips private, credential, and unsupported downloads`, async () => {
    const app = fixture();
    for (const candidate of [
      { ...item, incognito: true },
      ...["https://u:p@example.com/file", "https://@example.com/file", "http:////example.com/file",
        "https://example.com/file#part", "blob:https://example.com/file"].map((url) => ({ ...item, url })),
    ]) app.onCreated(candidate);
    await tick();
    assert.equal(app.calls.native.length, 0);
    assert.equal(app.calls.canceled.length, 0);
  });

  test(`${name}: starts without optional API and registers when permission is added`, async () => {
    const app = fixture({ apiAvailable: false });
    const api = app[name === "Chromium" ? "chrome" : "browser"];
    const ready = fixture();
    api.downloads = ready[name === "Chromium" ? "chrome" : "browser"].downloads;
    app.onAdded({ permissions: ["downloads"] });
    api.downloads.onCreated.fire(item);
    await tick();
    assert.equal(app.calls.native.length, 1);
    assert.deepEqual(ready.calls.canceled, [item.id]);
  });
}
