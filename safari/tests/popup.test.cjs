const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../Extension/Resources/popup.js"), "utf8");

function element() {
  const attributes = new Map();
  return {
    listeners: {}, children: [], classList: { toggle() {}, add() {}, remove() {} }, value: "", disabled: false, hidden: true,
    setAttribute(name, value) { attributes.set(name, value); },
    removeAttribute(name) { attributes.delete(name); },
    getAttribute(name) { return attributes.get(name) ?? null; },
    focus() {},
    addEventListener(name, listener) { this.listeners[name] = listener; },
    append(...items) { this.children.push(...items); },
    replaceChildren() { this.children = []; },
    querySelector() { return this.button; },
  };
}

test("Safari popup sends explicit site and file requests and refreshes status", async () => {
  const elements = Object.fromEntries(["#message", "#jobs", "#recent-status", "#page", "#link-form", "#url", "#collect-links", "#links-panel", "#links-count", "#collected-links", "#add-selected-links", "#links-status", "#refresh", "#connection-setup", "#connection-status", "#retry-connection"].map((id) => [id, element()]));
  elements["#link-form"].button = element();
  const calls = [];
  let recentJobs = [];
  const browser = {
    runtime: { async sendNativeMessage(host, request) {
      assert.equal(host, "net.getdexo.safari");
      calls.push(request);
      if (request.type === "status") return { ok: true, job_id: request.id, state: "completed" };
      return { ok: true, job_id: request.type === "enqueue_site" ? "abc123abc123" : "def456def456", state: "queued" };
    } },
    tabs: { async query() { return [{ url: "https://video.example/watch" }]; } },
    storage: { local: {
      async get() { return { recentJobs }; },
      async set(value) { recentJobs = value.recentJobs; },
    } },
  };
  const document = {
    querySelector(id) { return elements[id]; },
    createElement() { return element(); },
  };
  vm.runInNewContext(source, { browser, document, URL });
  await new Promise((resolve) => setImmediate(resolve));
  await elements["#page"].listeners.click();
  assert.equal(calls[0].type, "ping");
  assert.equal(calls.find((call) => call.type === "enqueue_site")?.url, "https://video.example/watch");
  elements["#url"].value = "https://files.example/archive.zip";
  await elements["#link-form"].listeners.submit({ preventDefault() {} });
  assert.equal(calls.filter((call) => call.type === "enqueue").length, 1);
  assert.equal(recentJobs.map((job) => job.id).join(","), "def456def456,abc123abc123");
  assert.equal(recentJobs[0].state, "completed");
  assert.match(elements["#message"].textContent, /Queued file job/);
});

test("Safari popup accepts a pasted magnet and labels its queued job", async () => {
  const elements = Object.fromEntries(["#message", "#jobs", "#recent-status", "#page", "#link-form", "#url", "#collect-links", "#links-panel", "#links-count", "#collected-links", "#add-selected-links", "#links-status", "#refresh", "#connection-setup", "#connection-status", "#retry-connection"].map((id) => [id, element()]));
  elements["#link-form"].button = element();
  const requests = [];
  let recentJobs = [];
  const browser = {
    runtime: { async sendNativeMessage(_host, request) {
      requests.push(request);
      if (request.type === "ping") return { ok: true };
      if (request.type === "status") return { ok: true, job_id: request.id, state: "queued" };
      return { ok: true, job_id: "abcdef123456", state: "queued" };
    } },
    tabs: { async query() { return [{ url: "https://example.com" }]; } },
    storage: { local: { async get() { return { recentJobs }; }, async set(value) { recentJobs = value.recentJobs; } } },
  };
  const document = { querySelector(id) { return elements[id]; }, createElement() { return element(); } };
  vm.runInNewContext(source, { browser, document, URL });
  await new Promise((resolve) => setImmediate(resolve));
  const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567";
  elements["#url"].value = magnet;
  await elements["#link-form"].listeners.submit({ preventDefault() {} });
  assert.equal(requests.find((request) => request.type === "enqueue_torrent")?.url, magnet);
  assert.equal(recentJobs[0].kind, "Torrent");
  assert.match(elements["#message"].textContent, /Queued torrent job/);

  elements["#url"].value = "file:///private/data";
  await elements["#link-form"].listeners.submit({ preventDefault() {} });
  assert.equal(requests.filter((request) => request.type === "enqueue_torrent").length, 1);
  assert.match(elements["#message"].textContent, /Enter an HTTP, HTTPS, FTP/);
});

test("Safari popup rejects an unconfirmed native queue reply", async () => {
  const elements = Object.fromEntries(["#message", "#jobs", "#recent-status", "#page", "#link-form", "#url", "#collect-links", "#links-panel", "#links-count", "#collected-links", "#add-selected-links", "#links-status", "#refresh", "#connection-setup", "#connection-status", "#retry-connection"].map((id) => [id, element()]));
  elements["#link-form"].button = element();
  let recentJobs = [];
  const browser = {
    runtime: { async sendNativeMessage() { return { ok: true, state: "queued" }; } },
    tabs: { async query() { return [{ url: "https://video.example/watch" }]; } },
    storage: { local: {
      async get() { return { recentJobs }; },
      async set(value) { recentJobs = value.recentJobs; },
    } },
  };
  const document = { querySelector(id) { return elements[id]; }, createElement() { return element(); } };
  vm.runInNewContext(source, { browser, document, URL });
  await new Promise((resolve) => setImmediate(resolve));
  await elements["#page"].listeners.click();
  assert.deepEqual(recentJobs, []);
  assert.match(elements["#message"].textContent, /did not confirm a queued job/);
});

test("Safari popup explains first-run setup and recovers after reconnect", async () => {
  const elements = Object.fromEntries(["#message", "#jobs", "#recent-status", "#page", "#link-form", "#url", "#collect-links", "#links-panel", "#links-count", "#collected-links", "#add-selected-links", "#links-status", "#refresh", "#connection-setup", "#connection-status", "#retry-connection"].map((id) => [id, element()]));
  elements["#link-form"].button = element();
  let connected = false;
  let recentJobs = [];
  const requests = [];
  const browser = {
    runtime: { async sendNativeMessage(host, request) {
      assert.equal(host, "net.getdexo.safari");
      requests.push(request);
      if (request.type === "ping") return connected ? { ok: true } : { ok: false, error: "Open Dexo for Safari once" };
      return { ok: true, job_id: "abc123abc123", state: "queued" };
    } },
    tabs: { async query() { return [{ url: "https://video.example/watch" }]; } },
    storage: { local: {
      async get() { return { recentJobs }; },
      async set(value) { recentJobs = value.recentJobs; },
    } },
  };
  const document = { querySelector(id) { return elements[id]; }, createElement() { return element(); } };
  vm.runInNewContext(source, { browser, document, URL });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(requests[0].type, "ping");
  assert.equal(elements["#connection-setup"].hidden, false);
  assert.match(elements["#connection-status"].textContent, /Safari cannot reach Dexo/);
  connected = true;
  await elements["#retry-connection"].listeners.click();
  assert.equal(elements["#connection-setup"].hidden, true);
  assert.equal(elements["#connection-status"].textContent, "");
  elements["#url"].value = "https://files.example/archive.zip";
  await elements["#link-form"].listeners.submit({ preventDefault() {} });
  assert.equal(recentJobs[0].id, "abc123abc123");
});
