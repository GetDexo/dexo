const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");

function popupFixture(source, firefox = false) {
  const listeners = new Map();
  const state = { recentJobs: [], autoHandoff: false };
  const body = {};
  const document = { body, activeElement: body, createElement: () => ({ append() {} }) };
  const element = (id) => {
    let disabled = false;
    return {
      id,
      classList: { toggle() {} },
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
  const nodes = new Map(["#message", "#jobs", "#page", "#link-form", "#url", "#refresh", "#auto-handoff", "#handoff-message"]
    .map((selector) => [selector, element(selector.slice(1))]));
  const button = element("submit");
  nodes.get("#link-form").querySelector = () => button;
  document.querySelector = (selector) => nodes.get(selector);
  let resolveNative;
  const sendNativeMessage = (_host, request, callback) => {
    if (request.type === "status") {
      if (firefox) return Promise.resolve({ ok: true, job_id: request.id, state: "queued" });
      callback({ ok: true, job_id: request.id, state: "queued" });
      return;
    }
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
  const api = { runtime: { sendNativeMessage }, storage: { local: storage }, permissions, tabs: { query(_query, callback) {
    const tabs = [{ url: "https://example.com/" }];
    return firefox ? Promise.resolve(tabs) : callback(tabs);
  } } };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, source), "utf8"), {
    document, URL, ...(firefox ? { browser: api } : { chrome: api }),
  });
  return { document, nodes, button, listeners, reply: (value) => resolveNative(value) };
}

for (const [name, source, firefox] of [
  ["Chromium", "chromium/popup.js", false],
  ["Firefox", "firefox/popup.js", true],
  ["Safari", "../safari/Extension/Resources/popup.js", false],
]) {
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
}

for (const [name, source, firefox] of [
  ["Chromium", "chromium/popup.js", false],
  ["Firefox", "firefox/popup.js", true],
]) {
  test(`${name} popup returns focus after changing browser handoff`, async () => {
    const popup = popupFixture(source, firefox);
    const toggle = popup.nodes.get("#auto-handoff");
    toggle.checked = true;
    toggle.focus();
    await popup.listeners.get("auto-handoff:change")();
    assert.equal(popup.document.activeElement, toggle);
  });
}
