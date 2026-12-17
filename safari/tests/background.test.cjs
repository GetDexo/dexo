const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../Extension/Resources/background.js"), "utf8");

test("Safari context menu sends a magnet to the shared torrent queue", async () => {
  let onClicked;
  const messages = [];
  const jobs = [];
  const titles = [];
  const browser = {
    runtime: {
      onInstalled: { addListener() {} },
      async sendNativeMessage(host, message) {
        messages.push({ host, message });
        return { ok: true, job_id: "abcdef123456", state: "queued" };
      },
    },
    contextMenus: { create() {}, onClicked: { addListener(listener) { onClicked = listener; } } },
    action: {
      async setBadgeText() {}, async setBadgeBackgroundColor() {},
      async setTitle(value) { titles.push(value.title); },
    },
    storage: { local: { async get() { return { recentJobs: [] }; }, async set(value) { jobs.push(...value.recentJobs); } } },
  };
  vm.runInNewContext(source, { browser, URL });
  const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567";
  onClicked({ menuItemId: "dexo-download-link", linkUrl: magnet }, { id: 3 });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(messages.length, 1);
  assert.equal(messages[0].host, "net.getdexo.safari");
  assert.equal(messages[0].message.type, "enqueue_torrent");
  assert.equal(messages[0].message.url, magnet);
  assert.equal(jobs[0].kind, "torrent");
  assert.match(titles.at(-1), /queued torrent job abcdef123456/);
});

test("Safari context menu keeps HTTP file handoff and rejects unsupported links", async () => {
  let onClicked;
  const messages = [];
  const badges = [];
  const browser = {
    runtime: { onInstalled: { addListener() {} }, async sendNativeMessage(_host, message) {
      messages.push(message);
      return { ok: true, job_id: "abcdef123456", state: "queued" };
    } },
    contextMenus: { create() {}, onClicked: { addListener(listener) { onClicked = listener; } } },
    action: { async setBadgeText(value) { badges.push(value.text); }, async setBadgeBackgroundColor() {}, async setTitle() {} },
    storage: { local: { async get() { return { recentJobs: [] }; }, async set() {} } },
  };
  vm.runInNewContext(source, { browser, URL });
  onClicked({ menuItemId: "dexo-download-link", linkUrl: "https://example.com/file.bin" }, { id: 3 });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(messages[0].type, "enqueue");
  for (const scheme of ["ftp", "ftps", "ftpes"]) {
    const url = `${scheme}://example.com/pub/file.bin`;
    onClicked({ menuItemId: "dexo-download-link", linkUrl: url }, { id: 3 });
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(messages.at(-1).type, "enqueue");
    assert.equal(messages.at(-1).url, url);
  }
  onClicked({ menuItemId: "dexo-download-link", linkUrl: "file:///private/data" }, { id: 3 });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(messages.length, 4);
  assert.equal(badges.at(-1), "ERR");
  for (const url of [
    "https://u:p@example.com/file", "https://@example.com/file", "http:////example.com/file",
    "https://example.com/file#part", "ftp://example.com/file?token=x", "magnet:?xt=urn:btih:xyz",
  ]) {
    onClicked({ menuItemId: "dexo-download-link", linkUrl: url }, { id: 3 });
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(messages.length, 4, url);
    assert.equal(badges.at(-1), "ERR", url);
  }
});

for (const reply of [{ ok: true, state: "queued" }, { ok: false, error: "service unavailable" }]) {
  test(`Safari context menu rejects unconfirmed reply: ${JSON.stringify(reply)}`, async () => {
    let onClicked;
    const badges = [];
    let stored = false;
    const browser = {
      runtime: { onInstalled: { addListener() {} }, async sendNativeMessage() { return reply; } },
      contextMenus: { create() {}, onClicked: { addListener(listener) { onClicked = listener; } } },
      action: {
        async setBadgeText(value) { badges.push(value.text); },
        async setBadgeBackgroundColor() {}, async setTitle() {},
      },
      storage: { local: { async get() { return { recentJobs: [] }; }, async set() { stored = true; } } },
    };
    vm.runInNewContext(source, { browser, URL });
    onClicked({ menuItemId: "dexo-download-link", linkUrl: "https://example.com/archive.zip" }, { id: 1 });
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(badges.at(-1), "ERR");
    assert.equal(stored, false);
  });
}
