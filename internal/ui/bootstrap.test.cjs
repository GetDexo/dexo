const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "bootstrap.js"), "utf8");
const token = "a".repeat(64);

function browser(hash, fetchImpl) {
  const entries = new Map();
  const urls = [];
  const context = {
    window: {}, URLSearchParams, JSON, Error,
    location: { hash, pathname: "/ui/", search: "" },
    history: { replaceState: (_state, _title, url) => urls.push(url) },
    sessionStorage: {
      getItem: (key) => entries.get(key) || null,
      setItem: (key, value) => entries.set(key, value),
    },
    fetch: fetchImpl,
  };
  vm.runInNewContext(source, context);
  return { api: context.window.DexoBootstrap, entries, urls, context };
}

test("launch code is cleared, exchanged, and retained for reload", async () => {
  const calls = [];
  const page = browser("#code=" + "b".repeat(64), async (url, options) => {
    calls.push({ url, options });
    return { ok: true, json: async () => ({ token }) };
  });
  const code = page.api.launchCode();
  assert.equal(code, "b".repeat(64));
  assert.deepEqual(page.urls, ["/ui/"]);
  assert.equal(await page.api.exchangeLaunchCode(code), token);
  assert.equal(page.entries.get("dexoToken"), token);
  assert.equal(calls[0].url, "/v1/ui/exchange");
  assert.equal(calls[0].options.method, "POST");
  assert.equal(calls[0].options.credentials, "omit");
  assert.equal(calls[0].options.mode, "same-origin");
  assert.deepEqual(JSON.parse(calls[0].options.body), { code });
  assert.equal(page.urls.some((url) => url.includes(token)), false);
  const reload = browser("", async () => { throw new Error("reload must not exchange again"); });
  reload.entries.set("dexoToken", page.entries.get("dexoToken"));
  assert.equal(reload.api.launchCode(), null);
  assert.equal(reload.context.sessionStorage.getItem("dexoToken"), token);
});

test("failed and invalid exchanges never save a token", async () => {
  for (const response of [
    { ok: false },
    { ok: true, json: async () => ({ token: "short" }) },
  ]) {
    const page = browser("#code=expired", async () => response);
    await assert.rejects(page.api.exchangeLaunchCode("expired"));
    assert.equal(page.entries.has("dexoToken"), false);
  }
});
