const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../Extension/Resources/popup.js"), "utf8");

function element() {
  return {
    listeners: {}, children: [], classList: { toggle() {} }, value: "", disabled: false,
    addEventListener(name, listener) { this.listeners[name] = listener; },
    append(...items) { this.children.push(...items); },
    replaceChildren() { this.children = []; },
    querySelector() { return this.button; },
  };
}

test("Safari popup sends explicit site and file requests and refreshes status", async () => {
  const elements = Object.fromEntries(["#message", "#jobs", "#page", "#link-form", "#url", "#refresh"].map((id) => [id, element()]));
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
  assert.equal(calls[0].type, "enqueue_site");
  assert.equal(calls[0].url, "https://video.example/watch");
  elements["#url"].value = "https://files.example/archive.zip";
  await elements["#link-form"].listeners.submit({ preventDefault() {} });
  assert.equal(calls.filter((call) => call.type === "enqueue").length, 1);
  assert.equal(recentJobs.map((job) => job.id).join(","), "def456def456,abc123abc123");
  assert.equal(recentJobs[0].state, "completed");
  assert.match(elements["#message"].textContent, /Queued file job/);
});

test("Safari popup rejects an unconfirmed native queue reply", async () => {
  const elements = Object.fromEntries(["#message", "#jobs", "#page", "#link-form", "#url", "#refresh"].map((id) => [id, element()]));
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
