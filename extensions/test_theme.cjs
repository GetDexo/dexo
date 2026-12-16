const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

const tick = () => new Promise((resolve) => setImmediate(resolve));

function fixture(browserName, initial = "system", dark = false, failSave = false) {
  const source = fs.readFileSync(path.join(__dirname, browserName, "theme.js"), "utf8");
  const attributes = new Map();
  const events = new Map();
  const button = {
    disabled: true, title: "",
    setAttribute(name, value) { attributes.set(name, value); },
    addEventListener(name, listener) { events.set(name, listener); },
  };
  const label = { textContent: "System" };
  const icon = { src: "icons/dexo-32.png" };
  const root = {
    setAttribute(name, value) { attributes.set(name, value); },
    removeAttribute(name) { attributes.delete(name); },
  };
  const media = { matches: dark, addEventListener(name, listener) { events.set(`media:${name}`, listener); } };
  const state = { theme: initial };
  const saves = [];
  const toolbarIcons = [];
  let runtime = { lastError: undefined };
  const local = browserName === "firefox" ? {
    async get(defaults) { return { ...defaults, ...state }; },
    async set(value) { if (failSave) throw new Error("storage unavailable"); saves.push(value.theme); Object.assign(state, value); },
  } : {
    get(defaults, callback) { callback({ ...defaults, ...state }); },
    set(value, callback) {
      if (failSave) runtime.lastError = { message: "storage unavailable" };
      else { saves.push(value.theme); Object.assign(state, value); }
      callback();
      runtime.lastError = undefined;
    },
  };
  const api = { runtime, storage: { local }, action: { setIcon(value) { toolbarIcons.push(value.path); return Promise.resolve(); } } };
  const document = { documentElement: root, querySelector(selector) {
    if (selector === "#theme-toggle") return button;
    if (selector === "#theme-label") return label;
    if (selector === ".brand img") return icon;
    throw new Error(`Unexpected selector: ${selector}`);
  } };
  vm.runInNewContext(source, { document, matchMedia: () => media, ...(browserName === "firefox" ? { browser: api } : { chrome: api }) });
  return { attributes, button, label, icon, media, state, saves, toolbarIcons,
    async click() { await events.get("click")(); },
    changeSystem(value) { media.matches = value; events.get("media:change")(); },
  };
}

for (const browserName of ["chromium", "firefox"]) {
  test(`${browserName}: system theme follows OS and explicit choice persists`, async () => {
    const app = fixture(browserName, "system", true);
    await tick();
    assert.equal(app.button.disabled, false);
    assert.equal(app.label.textContent, "System");
    assert.equal(app.attributes.has("data-theme"), false);
    assert.equal(app.attributes.get("data-effective-theme"), "dark");
    assert.equal(app.icon.src, "icons/dexo-32-dark.png");
    assert.equal(app.toolbarIcons.at(-1)[32], "icons/dexo-32-dark.png");
    app.changeSystem(false);
    assert.equal(app.attributes.get("data-effective-theme"), "light");
    assert.equal(app.icon.src, "icons/dexo-32.png");
    assert.equal(app.toolbarIcons.at(-1)[32], "icons/dexo-32.png");
    await app.click();
    assert.equal(app.state.theme, "light");
    assert.equal(app.attributes.get("data-theme"), "light");
    app.changeSystem(true);
    assert.equal(app.attributes.get("data-theme"), "light");
    await app.click();
    assert.equal(app.attributes.get("data-theme"), "dark");
    assert.equal(app.icon.src, "icons/dexo-32-dark.png");
    assert.equal(app.toolbarIcons.at(-1)[128], "icons/dexo-128-dark.png");
    await app.click();
    assert.equal(app.attributes.has("data-theme"), false);
    assert.deepEqual(app.saves, ["light", "dark", "system"]);
    assert.match(app.attributes.get("aria-label"), /Appearance: system/);
  });

  test(`${browserName}: saved theme loads; invalid value falls back to system`, async () => {
    const stored = fixture(browserName, "dark", false);
    await tick();
    assert.equal(stored.attributes.get("data-theme"), "dark");
    assert.equal(stored.label.textContent, "Dark");
    assert.equal(stored.icon.src, "icons/dexo-32-dark.png");
    assert.equal(stored.toolbarIcons.at(-1)[16], "icons/dexo-16-dark.png");
    const invalid = fixture(browserName, "unknown", false);
    await tick();
    assert.equal(invalid.attributes.has("data-theme"), false);
    assert.equal(invalid.label.textContent, "System");
  });

  test(`${browserName}: storage failure leaves appearance control usable`, async () => {
    const app = fixture(browserName, "system", false, true);
    await tick();
    await app.click();
    assert.equal(app.attributes.get("data-theme"), "light");
    assert.match(app.button.title, /could not be saved/);
  });
}

function luminance(hex) {
  const expanded = hex.length === 4 ? `#${[...hex.slice(1)].map((digit) => digit + digit).join("")}` : hex;
  const rgb = expanded.match(/[\da-f]{2}/gi).map((pair) => parseInt(pair, 16) / 255);
  const linear = rgb.map((value) => value <= .04045 ? value / 12.92 : ((value + .055) / 1.055) ** 2.4);
  return .2126 * linear[0] + .7152 * linear[1] + .0722 * linear[2];
}
function contrast(a, b) {
  const pair = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (pair[0] + .05) / (pair[1] + .05);
}

test("Chrome and Firefox ship the same self-contained popup and readable color pairs", () => {
  for (const file of ["popup.html", "popup.css", "theme.js"]) {
    assert.equal(fs.readFileSync(path.join(__dirname, "chromium", file), "utf8"), fs.readFileSync(path.join(__dirname, "firefox", file), "utf8"));
  }
  for (const browserName of ["chromium", "firefox"]) {
    const css = fs.readFileSync(path.join(__dirname, browserName, "popup.css"), "utf8");
    const html = fs.readFileSync(path.join(__dirname, browserName, "popup.html"), "utf8");
    assert.match(html, /<script src="theme\.js"><\/script>/);
    assert.doesNotMatch(css, /https?:\/\//);
    for (const font of ["manrope-latin.woff2", "newsreader-latin.woff2", "jetbrains-mono-latin.woff2"]) {
      assert.ok(fs.statSync(path.join(__dirname, browserName, "fonts", font)).size > 1000);
    }
  }
  const css = fs.readFileSync(path.join(__dirname, "chromium/popup.css"), "utf8");
  function palette(selector) {
    const start = css.indexOf(`${selector} {`);
    assert.ok(start >= 0, `missing ${selector} palette`);
    const block = css.slice(start, css.indexOf("}", start));
    return Object.fromEntries([...block.matchAll(/(--[\w-]+):\s*(#[\da-f]+)/gi)].map((match) => [match[1], match[2]]));
  }
  const light = palette(":root");
  const dark = palette('html[data-theme="dark"]');
  assert.equal(light["--bg"], "#f9f9f7");
  assert.equal(light["--accent"], "#b52800");
  assert.equal(dark["--bg"], "#1a1a18");
  assert.equal(dark["--accent"], "#ffb690");
  for (const [colors, pairs] of [
    [light, [["--bg", "--ink"], ["--bg", "--muted"], ["--surface", "--accent"], ["--bg", "--aqua"], ["--accent", "--accent-text"]]],
    [dark, [["--bg", "--ink"], ["--surface", "--muted"], ["--surface", "--accent"], ["--bg", "--aqua"], ["--accent", "--accent-text"]]],
  ]) for (const [background, text] of pairs) {
    assert.ok(contrast(colors[background], colors[text]) >= 4.5, `${background}/${text} lacks AA contrast`);
  }
});
