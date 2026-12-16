const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const vm = require("node:vm");
const path = require("node:path");

const source = fs.readFileSync(path.join(__dirname, "theme.js"), "utf8");

test("theme follows the system until a saved choice overrides it", () => {
  const listeners = {};
  const button = {
    textContent: "",
    attributes: {},
    setAttribute(name, value) { this.attributes[name] = value; },
    addEventListener(name, listener) { listeners[`button:${name}`] = listener; },
  };
  const root = { dataset: {} };
  const icon = { src: "/ui/logo.png" };
  const storage = new Map();
  const media = {
    matches: true,
    addEventListener(name, listener) { listeners[`media:${name}`] = listener; },
  };
  const context = {
    window: { matchMedia: () => media },
    document: {
      documentElement: root,
      querySelector: selector => selector === ".brand .mark" ? icon : null,
      getElementById: () => button,
      addEventListener(name, listener) { listeners[`document:${name}`] = listener; },
    },
    localStorage: {
      getItem: key => storage.get(key) || null,
      setItem: (key, value) => storage.set(key, value),
    },
  };
  vm.runInNewContext(source, context);
  listeners["document:DOMContentLoaded"]();
  assert.equal(root.dataset.theme, undefined);
  assert.equal(button.textContent, "Light mode");
  assert.equal(icon.src, "/ui/logo-dark.png");
  listeners["button:click"]();
  assert.equal(root.dataset.theme, "light");
  assert.equal(storage.get("dexo-theme"), "light");
  assert.equal(icon.src, "/ui/logo.png");
  media.matches = false;
  listeners["media:change"]();
  assert.equal(button.attributes["aria-label"], "Switch to dark mode");
});
