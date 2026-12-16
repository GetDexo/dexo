const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "../Extension/Resources/background.js"), "utf8");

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
    vm.runInNewContext(source, { browser });
    onClicked({ menuItemId: "dexo-download-link", linkUrl: "https://example.com/archive.zip" }, { id: 1 });
    await new Promise((resolve) => setImmediate(resolve));
    assert.equal(badges.at(-1), "ERR");
    assert.equal(stored, false);
  });
}
