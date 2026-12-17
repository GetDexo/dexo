// Exercises the real Firefox background script, native host binary, and Dexo
// service without requiring a signed Firefox extension or a user profile.
const assert = require("node:assert/strict");
const { spawn, spawnSync } = require("node:child_process");
const { createServer } = require("node:http");
const { connect } = require("node:net");
const fs = require("node:fs/promises");
const os = require("node:os");
const path = require("node:path");
const vm = require("node:vm");

const repo = path.resolve(__dirname, "..");
const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
async function until(label, check, timeout = 20000) {
  const end = Date.now() + timeout;
  while (Date.now() < end) {
    try { const result = await check(); if (result) return result; } catch { /* still starting */ }
    await delay(50);
  }
  throw new Error(`Timed out waiting for ${label}`);
}
async function portFree() {
  await new Promise((resolve, reject) => {
    const socket = connect({ host: "127.0.0.1", port: 39009 });
    socket.setTimeout(500);
    socket.once("connect", () => { socket.destroy(); reject(new Error("Dexo port 39009 is occupied; refusing to use another service")); });
    socket.once("error", (error) => { socket.destroy(); error.code === "ECONNREFUSED" ? resolve() : reject(error); });
    socket.once("timeout", () => { socket.destroy(); reject(new Error("Could not confirm Dexo port is free")); });
  });
}
function build(name, source, env, bin) {
  const executable = path.join(bin, name + (process.platform === "win32" ? ".exe" : ""));
  const result = spawnSync("go", ["build", "-o", executable, source], { cwd: repo, env, encoding: "utf8", timeout: 120000 });
  if (result.status !== 0) throw new Error(`Building ${name}: ${result.stderr || result.error}`);
  return executable;
}
function nativeMessage(host, env, request) {
  return new Promise((resolve, reject) => {
    const child = spawn(host, [], { env, stdio: ["pipe", "pipe", "pipe"] });
    const timeout = setTimeout(() => {
      child.kill("SIGKILL");
      reject(new Error("Native host timed out after 10 seconds"));
    }, 10000);
    const finish = (callback) => (value) => { clearTimeout(timeout); callback(value); };
    const input = Buffer.from(JSON.stringify(request));
    const header = Buffer.alloc(4); header.writeUInt32LE(input.length);
    let output = Buffer.alloc(0), diagnostics = "";
    child.stdout.on("data", (chunk) => { output = Buffer.concat([output, chunk]); });
    child.stderr.on("data", (chunk) => { diagnostics += chunk.toString(); });
    child.on("error", finish(reject));
    child.on("close", (code) => {
      clearTimeout(timeout);
      if (code !== 0) return reject(new Error(`Native host exited ${code}: ${diagnostics}`));
      if (output.length < 4) return reject(new Error("Native host returned no frame"));
      const size = output.readUInt32LE(0);
      if (size > 64 * 1024 || output.length !== 4 + size) return reject(new Error("Native host returned malformed frame"));
      try { resolve(JSON.parse(output.subarray(4).toString())); } catch (error) { reject(error); }
    });
    child.stdin.end(Buffer.concat([header, input]));
  });
}
async function main() {
  await portFree();
  const temporary = await fs.mkdtemp(path.join(os.tmpdir(), "dexo-firefox-smoke-"));
  const home = path.join(temporary, "home"), stateDir = path.join(temporary, "state"), bin = path.join(temporary, "bin");
  await fs.mkdir(home); await fs.mkdir(bin);
  const cache = spawnSync("go", ["env", "GOMODCACHE"], { encoding: "utf8" }).stdout.trim();
  const env = { ...process.env, HOME: home, XDG_CONFIG_HOME: path.join(home, ".config"), DEXO_HOME: stateDir, GOMODCACHE: cache };
  let service, fixture;
  try {
    const dxo = build("dxo", "./cmd/dxo", env, bin);
    const host = build("dexo-native-host", "./cmd/dexo-native-host", env, bin);
    const body = Buffer.from("dexo firefox integration fixture\n");
    fixture = createServer((_req, res) => { res.writeHead(200, { "Content-Type": "application/octet-stream", "Content-Length": body.length }); res.end(body); });
    await new Promise((resolve) => fixture.listen(0, "127.0.0.1", resolve));
    const url = `http://127.0.0.1:${fixture.address().port}/firefox.bin`;
    service = spawn(dxo, ["serve"], { env, stdio: "ignore", detached: process.platform !== "win32" });
    await until("isolated service", async () => {
      const token = (await fs.readFile(path.join(stateDir, "token"), "utf8")).trim();
      const response = await fetch("http://127.0.0.1:39009/v1/jobs", { headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500) });
      return response.ok;
    });
    const state = { autoHandoff: false, recentJobs: [] };
    const calls = { canceled: [], badges: [], native: [] };
    let menuClick, downloadCreated;
    const browser = {
      runtime: { id: "bridge@getdexo.net", onInstalled: { addListener() {} }, async sendNativeMessage(name, message) {
        assert.equal(name, "net.getdexo.bridge");
        calls.native.push(message);
        return nativeMessage(host, env, message);
      } },
      contextMenus: { create() {}, onClicked: { addListener(fn) { menuClick = fn; } } },
      action: { async setBadgeText(value) { calls.badges.push(value.text); }, async setBadgeBackgroundColor() {}, async setTitle() {} },
      storage: { local: { async get(defaults) { return { ...defaults, ...state }; }, async set(value) { Object.assign(state, value); } } },
      permissions: { async contains() { return true; }, onAdded: { addListener() {} } },
      downloads: { onCreated: { hasListener(fn) { return fn === downloadCreated; }, addListener(fn) { downloadCreated = fn; } },
        async search() { return [{ state: "in_progress", danger: "safe" }]; },
        async cancel(id) {
          assert.ok(calls.native.some((entry) => entry.type === "enqueue"));
          assert.equal(state.recentJobs[0]?.url, url, "a confirmed Dexo job must precede cancellation");
          calls.canceled.push(id);
        } },
    };
    const source = await fs.readFile(path.join(__dirname, "firefox/background.js"), "utf8");
    vm.runInNewContext(source, { browser, URL });
    assert.equal(typeof menuClick, "function");
    assert.equal(typeof downloadCreated, "function");
    menuClick({ menuItemId: "dexo-download-link", linkUrl: url }, { id: 1 });
    const explicit = await until("explicit Firefox link handoff", () => state.recentJobs[0]?.url === url && state.recentJobs[0]);
    assert.match(explicit.id, /^[0-9a-f]{12}$/);
    await until("completed explicit job", async () => (await nativeMessage(host, env, { type: "status", id: explicit.id })).state === "completed");
    const files = await fs.readdir(path.join(home, "Downloads"));
    assert.ok(files.some((name) => name.startsWith("firefox-dexo-") && name.endsWith(".bin")));
    const first = files.find((name) => name.startsWith("firefox-dexo-"));
    assert.deepEqual(await fs.readFile(path.join(home, "Downloads", first)), body);
    assert.deepEqual(calls.canceled, [], "explicit context-menu handoff does not cancel a browser download");

    const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Dexo";
    menuClick({ menuItemId: "dexo-download-link", linkUrl: magnet }, { id: 1 });
    const torrent = await until("explicit magnet handoff", () => state.recentJobs[0]?.url === magnet && state.recentJobs[0]);
    assert.equal(torrent.kind, "torrent");
    assert.ok(calls.native.some((entry) => entry.type === "enqueue_torrent" && entry.url === magnet));
    const token = (await fs.readFile(path.join(stateDir, "token"), "utf8")).trim();
    const torrentResponse = await fetch(`http://127.0.0.1:39009/v1/jobs/${torrent.id}`, { headers: { Authorization: `Bearer ${token}` } });
    assert.equal(torrentResponse.status, 200);
    assert.equal((await torrentResponse.json()).type, "torrent");
    assert.deepEqual(calls.canceled, [], "magnet context-menu handoff does not cancel a browser download");

    state.autoHandoff = true;
    downloadCreated({ id: 42, state: "in_progress", danger: "safe", url });
    await until("confirmed download-event handoff", () => calls.canceled.includes(42));
    const auto = state.recentJobs[0];
    assert.notEqual(auto.id, explicit.id);
    await until("completed automatic job", async () => (await nativeMessage(host, env, { type: "status", id: auto.id })).state === "completed");
    assert.equal(calls.badges.at(-1), "OK");

    const prior = calls.canceled.length;
    const realNative = browser.runtime.sendNativeMessage;
    browser.runtime.sendNativeMessage = async () => { throw new Error("host unavailable"); };
    downloadCreated({ id: 43, state: "in_progress", danger: "safe", url });
    await until("host failure badge", () => calls.badges.at(-1) === "ERR");
    assert.equal(calls.canceled.length, prior, "host failure must leave browser download running");
    browser.runtime.sendNativeMessage = realNative;

    // Execute the shipped popup too. The DOM adapter supplies only the small
    // browser surface the popup uses; native messaging still runs the real
    // host process and reaches the live isolated Dexo service.
    function element() {
      const listeners = new Map();
      return {
        textContent: "", value: "", disabled: false, checked: false, children: [],
        classList: { toggle() {}, add() {}, remove() {} },
        setAttribute() {}, removeAttribute() {}, focus() {},
        addEventListener(name, fn) { listeners.set(name, fn); },
        async fire(name, event = {}) { return listeners.get(name)?.(event); },
        replaceChildren() { this.children = []; },
        append(...children) { this.children.push(...children); },
        querySelector() { return element(); },
      };
    }
    const selectors = new Map(["#message", "#jobs", "#recent-status", "#page", "#link-form", "#url", "#collect-links", "#links-panel", "#links-count", "#collected-links", "#add-selected-links", "#links-status", "#auto-handoff", "#handoff-message", "#refresh", "#connection-setup", "#connection-status", "#retry-connection", "#extension-id"].map((selector) => [selector, element()]));
    selectors.get("#connection-setup").hidden = true;
    const pageURL = new URL("/page", url).href;
    const links = ["/collect-a.bin", "/collect-unselected.bin", "/collect-b.bin",
      "javascript:alert(1)", `http://user:secret@127.0.0.1:${fixture.address().port}/credential.bin`,
      "/collect-a.bin#duplicate", "ftps://example.com/private.bin?query=1",
      ...Array.from({ length: 203 }, (_, index) => `/extra-${index}.bin`)];
    const anchors = links.map((href) => ({ textContent: href, getAttribute(name) { return name === "href" ? href : null; } }));
    const document = {
      baseURI: pageURL,
      querySelector(selector) { assert.ok(selectors.has(selector), `unexpected popup selector ${selector}`); return selectors.get(selector); },
      querySelectorAll(selector) { assert.equal(selector, "a[href]"); return anchors; },
      createElement: element,
    };
    let currentTab = { id: 7, url: pageURL };
    browser.tabs = { async query() { return [currentTab]; } };
    // The DOM and tab grant are supplied by this harness; the shipped popup
    // collector and its native-host submissions run unchanged.
    browser.scripting = { async executeScript({ target, func }) {
      assert.equal(target.tabId, currentTab.id);
      return [{ result: func() }];
    } };
    browser.permissions.request = async () => true;
    browser.permissions.remove = async () => true;
    vm.runInNewContext(await fs.readFile(path.join(__dirname, "firefox/popup.js"), "utf8"), { browser, document, URL });
    await until("popup initial recent jobs and host connection", () => selectors.get("#jobs").children.length === 3 && selectors.get("#connection-setup").hidden);
    assert.equal(selectors.get("#extension-id").textContent, "bridge@getdexo.net");
    browser.runtime.sendNativeMessage = async () => { throw new Error("host unavailable"); };
    await selectors.get("#retry-connection").fire("click");
    assert.equal(selectors.get("#connection-setup").hidden, false);
    assert.match(selectors.get("#connection-status").textContent, /native-host setup/);
    browser.runtime.sendNativeMessage = realNative;
    await selectors.get("#retry-connection").fire("click");
    assert.equal(selectors.get("#connection-setup").hidden, true);
    selectors.get("#url").value = url;
    await selectors.get("#link-form").fire("submit", { preventDefault() {} });
    const popupJob = state.recentJobs[0];
    assert.notEqual(popupJob.id, auto.id);
    assert.match(selectors.get("#message").textContent, new RegExp(`Queued file job ${popupJob.id}`));
    await until("completed popup job", async () => (await nativeMessage(host, env, { type: "status", id: popupJob.id })).state === "completed");
    await selectors.get("#refresh").fire("click");
    await until("refreshed popup status", () => state.recentJobs[0]?.id === popupJob.id && state.recentJobs[0]?.state === "completed");
    assert.equal(selectors.get("#jobs").children[0].children[0].textContent, "File: completed");
    await selectors.get("#collect-links").fire("click");
    const collected = selectors.get("#collected-links").children;
    assert.equal(collected.length, 200, "collector caps the displayed list at 200 distinct valid links");
    assert.match(selectors.get("#links-count").textContent, /^200 distinct links found/);
    assert.equal(selectors.get("#links-panel").hidden, false);
    assert.ok(collected.every((row) => !/javascript:|credential\.bin|duplicate|private\.bin/.test(row.children[0].children[1].children[0].textContent)));
    const checkbox = (index) => collected[index].children[0].children[0];
    for (let index = 0; index < 51; index++) {
      checkbox(index).checked = true;
      await checkbox(index).fire("change");
    }
    const queuedBefore = calls.native.filter((entry) => entry.type === "enqueue").length;
    await selectors.get("#add-selected-links").fire("click");
    assert.match(selectors.get("#links-status").textContent, /Choose at most 50 links/);
    assert.equal(calls.native.filter((entry) => entry.type === "enqueue").length, queuedBefore);
    for (let index = 1; index < 51; index++) {
      if (index === 2) continue;
      checkbox(index).checked = false;
      await checkbox(index).fire("change");
    }
    await selectors.get("#add-selected-links").fire("click");
    const queuedLinks = calls.native.filter((entry) => entry.type === "enqueue").slice(queuedBefore);
    assert.deepEqual(queuedLinks.map((entry) => entry.url), [
      new URL("/collect-a.bin", pageURL).href, new URL("/collect-b.bin", pageURL).href,
    ], "only checked links reach the native host");
    assert.match(selectors.get("#links-status").textContent, /^Queued 2 links\./);
    for (const entry of state.recentJobs.slice(0, 2)) {
      await until("completed selected-link job", async () => (await nativeMessage(host, env, { type: "status", id: entry.id })).state === "completed");
    }
    checkbox(1).checked = true;
    await checkbox(1).fire("change");
    currentTab = { ...currentTab, url: new URL("/other-page", pageURL).href };
    await selectors.get("#add-selected-links").fire("click");
    assert.match(selectors.get("#links-status").textContent, /Page changed\. Collect links again/);
    assert.equal(calls.native.filter((entry) => entry.type === "enqueue").length, queuedBefore + 2);
    currentTab = { ...currentTab, url: pageURL };
    await selectors.get("#collect-links").fire("click");
    const retryCheckbox = selectors.get("#collected-links").children[0].children[0].children[0];
    retryCheckbox.checked = true;
    await retryCheckbox.fire("change");
    browser.runtime.sendNativeMessage = async () => { throw new Error("host unavailable"); };
    await selectors.get("#add-selected-links").fire("click");
    assert.equal(selectors.get("#connection-setup").hidden, false);
    assert.equal(selectors.get("#collected-links").children[0].children[0].children[0].checked, true,
      "host failure keeps the selected link for retry");
    assert.equal(calls.native.filter((entry) => entry.type === "enqueue").length, queuedBefore + 2);
    browser.runtime.sendNativeMessage = realNative;
    await selectors.get("#add-selected-links").fire("click");
    assert.equal(calls.native.filter((entry) => entry.type === "enqueue").length, queuedBefore + 3);
    assert.match(selectors.get("#links-status").textContent, /^Queued 1 link\./);
    console.log(`Firefox background and popup → native host → Dexo service: explicit ${explicit.id}, automatic ${auto.id}, popup ${popupJob.id}, selected links; host failure retained browser download and selection`);
  } finally {
    if (service?.pid) {
      try { process.platform === "win32" ? service.kill() : process.kill(-service.pid, "SIGTERM"); } catch { /* exited */ }
      await delay(200);
      try { if (process.platform !== "win32") process.kill(-service.pid, "SIGKILL"); } catch { /* exited */ }
    }
    if (fixture) await new Promise((resolve) => fixture.close(resolve));
    await fs.rm(temporary, { recursive: true, force: true });
  }
}
main().catch((error) => { console.error(error); process.exitCode = 1; });
