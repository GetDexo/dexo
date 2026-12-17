const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

function popupFixture(source, firefox = false, initialPingAvailable = true, tabURL = "https://example.com/") {
  const listeners = new Map();
  const nativeRequests = [];
  const state = { recentJobs: [], autoHandoff: false };
  const body = {};
  const document = { body, activeElement: body, createElement: () => ({ append() {} }) };
  const element = (id) => {
    let disabled = false;
    const attributes = new Map();
    return {
      id,
      classList: { toggle() {} },
      setAttribute(name, value) { attributes.set(name, value); },
      removeAttribute(name) { attributes.delete(name); },
      getAttribute(name) { return attributes.get(name) ?? null; },
      addEventListener(type, listener) { listeners.set(`${id}:${type}`, listener); },
      append() {}, replaceChildren() {},
      focus() { document.activeElement = this; },
      get disabled() { return disabled; },
      set disabled(value) {
        disabled = value;
        if (value && document.activeElement === this) document.activeElement = body;
      },
    };
  };
  const nodes = new Map(["#message", "#jobs", "#recent-status", "#page", "#link-form", "#url", "#refresh", "#auto-handoff", "#handoff-message", "#connection-setup", "#connection-status", "#retry-connection", "#extension-id-row", "#extension-id"]
    .map((selector) => [selector, element(selector.slice(1))]));
  nodes.get("#connection-setup").hidden = true;
  const button = element("submit");
  nodes.get("#link-form").querySelector = () => button;
  document.querySelector = (selector) => nodes.get(selector);
  let resolveNative;
  let pingAvailable = initialPingAvailable;
  const runtime = { id: "abcdefghijklmnop", sendNativeMessage: null };
  const sendNativeMessage = (_host, request, callback) => {
    if (request.type === "ping") {
      if (firefox) return pingAvailable ? Promise.resolve({ ok: true }) : Promise.reject(new Error("Specified native messaging host not found."));
      if (!pingAvailable) runtime.lastError = { message: "Specified native messaging host not found." };
      callback(pingAvailable ? { ok: true } : undefined);
      delete runtime.lastError;
      return;
    }
    if (request.type === "status") {
      if (firefox) return Promise.resolve({ ok: true, job_id: request.id, state: "queued" });
      callback({ ok: true, job_id: request.id, state: "queued" });
      return;
    }
    nativeRequests.push(request);
    return new Promise((resolve) => { resolveNative = (reply) => {
      if (firefox) resolve(reply);
      else { callback(reply); resolve(); }
    }; });
  };
  const storage = {
    get(defaults, callback) {
      const result = { ...defaults, ...state };
      if (firefox) return Promise.resolve(result);
      callback(result);
    },
    set(value, callback) {
      Object.assign(state, value);
      if (firefox) return Promise.resolve();
      callback();
    },
  };
  const permissions = {
    contains(_query, callback) { if (firefox) return Promise.resolve(true); callback(true); },
    request(_query, callback) { if (firefox) return Promise.resolve(true); callback(true); },
    remove(_query, callback) { if (firefox) return Promise.resolve(true); callback(true); },
  };
  runtime.sendNativeMessage = sendNativeMessage;
  const api = { runtime, storage: { local: storage }, permissions, tabs: { query(_query, callback) {
    const tabs = [{ url: tabURL }];
    return firefox ? Promise.resolve(tabs) : callback(tabs);
  } } };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, source), "utf8"), {
    document, URL, ...(firefox ? { browser: api } : { chrome: api }),
  });
  return { document, nodes, button, listeners, nativeRequests, reply: (value) => resolveNative(value), setPingAvailable: (value) => { pingAvailable = value; } };
}

for (const [name, source, firefox] of [
  ["Chromium", "chromium/popup.js", false],
  ["Firefox", "firefox/popup.js", true],
]) {
  test(`${name} popup shows setup and recovers when the native host is installed`, async () => {
    const popup = popupFixture(source, firefox, false);
    await new Promise(setImmediate);
    assert.equal(popup.nodes.get("#connection-setup").hidden, false);
    assert.match(popup.nodes.get("#connection-status").textContent, /native-host setup/);
    if (!firefox) assert.equal(popup.nodes.get("#extension-id").textContent, "abcdefghijklmnop");
    const retry = popup.nodes.get("#retry-connection");
    retry.focus();
    await popup.listeners.get("retry-connection:click")();
    assert.equal(popup.document.activeElement, retry);
    popup.setPingAvailable(true);
    await popup.listeners.get("retry-connection:click")();
    assert.equal(popup.nodes.get("#connection-setup").hidden, true);
    assert.equal(popup.document.activeElement, popup.nodes.get("#page"));
  });
}

test("Safari popup accepts anonymous FTP family links and rejects URL secrets", async () => {
  for (const scheme of ["ftp", "ftps", "ftpes"]) {
    const popup = popupFixture("../safari/Extension/Resources/popup.js");
    popup.nodes.get("#url").value = `${scheme}://example.com/archive.zip`;
    const submission = popup.listeners.get("link-form:submit")({ preventDefault() {} });
    assert.equal(popup.nativeRequests[0]?.type, "enqueue");
    popup.reply({ ok: true, job_id: "abc123abc123", state: "queued" });
    await submission;
  }
  for (const suffix of ["?token=secret", "#section"]) {
    const popup = popupFixture("../safari/Extension/Resources/popup.js");
    popup.nodes.get("#url").value = `ftp://example.com/archive.zip${suffix}`;
    await popup.listeners.get("link-form:submit")({ preventDefault() {} });
    assert.equal(popup.nativeRequests.length, 0);
  }
  const popup = popupFixture("../safari/Extension/Resources/popup.js");
  popup.nodes.get("#url").value = "ftp://user:password@example.com/archive.zip";
  await popup.listeners.get("link-form:submit")({ preventDefault() {} });
  assert.equal(popup.nativeRequests.length, 0);
});

for (const [name, source, firefox] of [
  ["Chromium", "chromium/popup.js", false],
  ["Firefox", "firefox/popup.js", true],
  ["Safari", "../safari/Extension/Resources/popup.js", false],
]) {
  test(`${name} popup rejects credential-bearing page URLs before native handoff`, async () => {
    for (const url of ["https://user:secret@example.com/watch", "https://@example.com/watch"]) {
      const popup = popupFixture(source, firefox, true, url);
      await popup.listeners.get("page:click")();
      assert.equal(popup.nativeRequests.length, 0);
      assert.match(popup.nodes.get("#message").textContent, /without embedded credentials/);
    }
  });

  test(`${name} popup still hands off an ordinary media page`, async () => {
    const url = "https://example.com/watch#chapter-2";
    const popup = popupFixture(source, firefox, true, url);
    const submission = popup.listeners.get("page:click")();
    await new Promise(setImmediate);
    assert.equal(popup.nativeRequests.length, 1);
    assert.equal(popup.nativeRequests[0].type, "enqueue_site");
    assert.equal(popup.nativeRequests[0].url, url);
    popup.reply({ ok: true, job_id: "abc123abc123", state: "queued" });
    await submission;
  });

  test(`${name} popup rejects empty user-info in a pasted file link`, async () => {
    const popup = popupFixture(source, firefox);
    popup.nodes.get("#url").value = "https://@example.com/file.zip";
    await popup.listeners.get("link-form:submit")({ preventDefault() {} });
    assert.equal(popup.nativeRequests.length, 0);
    assert.equal(popup.nodes.get("#url").getAttribute("aria-invalid"), "true");
  });

  test(`${name} popup returns focus to a submitted button`, async () => {
    const popup = popupFixture(source, firefox);
    popup.nodes.get("#url").value = "https://example.com/file.zip";
    popup.button.focus();
    const submission = popup.listeners.get("link-form:submit")({ preventDefault() {} });
    assert.equal(popup.document.activeElement, popup.document.body);
    popup.reply({ ok: true, job_id: "abc123abc123", state: "queued" });
    await submission;
    assert.equal(popup.document.activeElement, popup.button);
  });

  test(`${name} popup does not steal focus moved during submission`, async () => {
    const popup = popupFixture(source, firefox);
    popup.nodes.get("#url").value = "https://example.com/file.zip";
    popup.button.focus();
    const submission = popup.listeners.get("link-form:submit")({ preventDefault() {} });
    const other = popup.nodes.get("#refresh");
    other.focus();
    popup.reply({ ok: true, job_id: "abc123abc123", state: "queued" });
    await submission;
    assert.equal(popup.document.activeElement, other);
  });

  test(`${name} popup focuses an invalid link and clears its error when edited`, async () => {
    const popup = popupFixture(source, firefox);
    const url = popup.nodes.get("#url");
    url.value = "not a URL";
    popup.button.focus();
    await popup.listeners.get("link-form:submit")({ preventDefault() {} });
    assert.equal(popup.document.activeElement, url);
    assert.equal(url.getAttribute("aria-invalid"), "true");
    assert.equal(popup.nativeRequests.length, 0);
    popup.listeners.get("url:input")();
    assert.equal(url.getAttribute("aria-invalid"), null);
  });
}

for (const [name, source, firefox] of [
  ["Chromium", "chromium/popup.js", false],
  ["Firefox", "firefox/popup.js", true],
]) {
  test(`${name} popup sends pasted magnet links as torrent jobs`, async () => {
    const popup = popupFixture(source, firefox);
    const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567";
    popup.nodes.get("#url").value = magnet;
    const submission = popup.listeners.get("link-form:submit")({ preventDefault() {} });
    assert.equal(popup.nativeRequests.length, 1);
    assert.equal(popup.nativeRequests[0].type, "enqueue_torrent");
    assert.equal(popup.nativeRequests[0].url, magnet);
    popup.reply({ ok: true, job_id: "abc123abc123", state: "queued" });
    await submission;
    assert.match(popup.nodes.get("#message").textContent, /Queued torrent job/);
    assert.match(popup.nodes.get("#recent-status").textContent, /Checked 1 recent job status/);
  });

  test(`${name} popup accepts anonymous FTP family links and rejects URL secrets`, async () => {
    for (const scheme of ["ftp", "ftps", "ftpes"]) {
      const popup = popupFixture(source, firefox);
      popup.nodes.get("#url").value = `${scheme}://example.com/archive.zip`;
      const submission = popup.listeners.get("link-form:submit")({ preventDefault() {} });
      assert.equal(popup.nativeRequests[0]?.type, "enqueue");
      popup.reply({ ok: true, job_id: "abc123abc123", state: "queued" });
      await submission;
    }
    for (const suffix of ["?token=secret", "#section"]) {
      const popup = popupFixture(source, firefox);
      popup.nodes.get("#url").value = `ftp://example.com/archive.zip${suffix}`;
      await popup.listeners.get("link-form:submit")({ preventDefault() {} });
      assert.equal(popup.nativeRequests.length, 0);
    }
    const popup = popupFixture(source, firefox);
    popup.nodes.get("#url").value = "ftp://user:password@example.com/archive.zip";
    await popup.listeners.get("link-form:submit")({ preventDefault() {} });
    assert.equal(popup.nativeRequests.length, 0);
  });

  test(`${name} popup returns focus after changing browser handoff`, async () => {
    const popup = popupFixture(source, firefox);
    const toggle = popup.nodes.get("#auto-handoff");
    toggle.checked = true;
    toggle.focus();
    await popup.listeners.get("auto-handoff:change")();
    assert.equal(popup.document.activeElement, toggle);
  });
}
