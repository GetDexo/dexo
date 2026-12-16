const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const source = fs.readFileSync(path.join(__dirname, "site.js"), "utf8");

function fixture(dark) {
  const listeners = new Map();
  const icons = [{ src: "" }, { src: "" }];
  const favicon = { href: "" };
  const themeColor = { content: "", setAttribute(_name, value) { this.content = value; } };
  const symbol = { textContent: "" };
  const word = { textContent: "" };
  const button = {
    setAttribute() {},
    addEventListener(name, callback) { listeners.set(`button:${name}`, callback); },
    querySelector(selector) { return selector === "[data-theme-symbol]" ? symbol : word; },
  };
  const root = {
    theme: null,
    getAttribute() { return this.theme; },
    setAttribute(_name, value) { this.theme = value; },
  };
  const media = { matches: dark, addEventListener(name, callback) { listeners.set(`media:${name}`, callback); } };
  const storage = new Map();
  const document = {
    documentElement: root,
    querySelector(selector) {
      if (selector === "[data-theme-toggle]") return button;
      if (selector === 'meta[name="theme-color"]') return themeColor;
      if (selector === 'link[rel="icon"]') return favicon;
      if (selector === ".mobile-nav") return null;
      throw new Error(`Unexpected selector ${selector}`);
    },
    querySelectorAll(selector) {
      if (selector !== ".brand img") throw new Error(`Unexpected selector ${selector}`);
      return icons;
    },
  };
  vm.runInNewContext(source, {
    document,
    window: { matchMedia: () => media },
    localStorage: {
      getItem: key => storage.get(key) || null,
      setItem: (key, value) => storage.set(key, value),
    },
  });
  return {
    root, icons, favicon, themeColor, storage,
    click() { listeners.get("button:click")(); },
    changeSystem(value) { media.matches = value; listeners.get("media:change")({ matches: value }); },
  };
}

test("website brand and favicon follow the selected light and dark theme", () => {
  const app = fixture(true);
  assert.equal(app.root.theme, "dark");
  assert.deepEqual(app.icons.map(icon => icon.src), ["/assets/dexo-icon-dark.png", "/assets/dexo-icon-dark.png"]);
  assert.equal(app.favicon.href, "/assets/dexo-icon-dark.png");
  assert.equal(app.themeColor.content, "#1a1a18");

  app.click();
  assert.equal(app.root.theme, "light");
  assert.equal(app.storage.get("dexo-theme"), "light");
  assert.deepEqual(app.icons.map(icon => icon.src), ["/assets/dexo-icon.png", "/assets/dexo-icon.png"]);
  assert.equal(app.favicon.href, "/assets/dexo-icon.png");
  assert.equal(app.themeColor.content, "#f9f9f7");

  app.changeSystem(true);
  assert.equal(app.root.theme, "light");
  const system = fixture(false);
  system.changeSystem(true);
  assert.equal(system.root.theme, "dark");
  assert.equal(system.favicon.href, "/assets/dexo-icon-dark.png");
});
