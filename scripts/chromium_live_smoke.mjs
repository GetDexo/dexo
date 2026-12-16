// Live Chrome for Testing smoke. Node 24+ is required for its built-in WebSocket.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { access, mkdtemp, mkdir, readFile, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const browserBinary = process.env.CHROME_FOR_TESTING;
if (!browserBinary) throw new Error("Set CHROME_FOR_TESTING to a Chrome for Testing executable.");
if (typeof WebSocket !== "function") throw new Error("Node 24+ with built-in WebSocket is required.");

const extension = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../extensions/chromium");
// This smoke intentionally checks the missing-host path. Avoid sending a job
// to a user's installed Dexo host if Chrome resolves manifests outside HOME.
for (const manifest of [
  path.join(os.homedir(), "Library/Application Support/Google/Chrome/NativeMessagingHosts/net.getdexo.bridge.json"),
  path.join(os.homedir(), "Library/Application Support/Google/Chrome for Testing/NativeMessagingHosts/net.getdexo.bridge.json"),
  path.join(os.homedir(), ".config/google-chrome/NativeMessagingHosts/net.getdexo.bridge.json"),
  path.join(os.homedir(), ".config/chromium/NativeMessagingHosts/net.getdexo.bridge.json"),
]) {
  try { await access(manifest); throw new Error(`Dexo native host is installed at ${manifest}; run this test on a clean CI user.`); }
  catch (error) { if (error.code !== "ENOENT") throw error; }
}

const temporary = await mkdtemp(path.join(os.tmpdir(), "dexo-chromium-smoke-"));
const profile = path.join(temporary, "profile");
const home = path.join(temporary, "home");
await mkdir(home, { recursive: true });

const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
async function until(label, read, timeout = 20000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    try {
      const value = await read();
      if (value) return value;
    } catch { /* The browser may still be starting. */ }
    await delay(100);
  }
  throw new Error(`Timed out waiting for ${label}`);
}

class DevTools {
  constructor(socket) {
    this.socket = socket;
    this.nextID = 1;
    this.pending = new Map();
    socket.addEventListener("message", (event) => {
      const message = JSON.parse(event.data);
      const pending = this.pending.get(message.id);
      if (!pending) return;
      this.pending.delete(message.id);
      clearTimeout(pending.timer);
      message.error ? pending.reject(new Error(message.error.message)) : pending.resolve(message.result);
    });
  }

  static async connect(url) {
    const socket = new WebSocket(url);
    await new Promise((resolve, reject) => {
      socket.addEventListener("open", resolve, { once: true });
      socket.addEventListener("error", reject, { once: true });
    });
    return new DevTools(socket);
  }

  call(method, params = {}) {
    const id = this.nextID++;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        this.pending.delete(id);
        reject(new Error(`DevTools timeout: ${method}`));
      }, 10000);
      this.pending.set(id, { resolve, reject, timer });
      this.socket.send(JSON.stringify({ id, method, params }));
    });
  }

  async evaluate(expression) {
    const result = await this.call("Runtime.evaluate", {
      expression, awaitPromise: true, returnByValue: true, userGesture: true,
    });
    if (result.exceptionDetails) throw new Error(result.exceptionDetails.exception?.description || result.exceptionDetails.text);
    return result.result.value;
  }

  close() { this.socket.close(); }
}

let chrome;
let root;
let popup;
let log = "";
try {
  chrome = spawn(browserBinary, [
    "--headless=new", "--disable-gpu", "--disable-background-networking", "--no-first-run",
    "--no-default-browser-check", `--user-data-dir=${profile}`, "--remote-debugging-port=0",
    `--disable-extensions-except=${extension}`, `--load-extension=${extension}`, "about:blank",
  ], {
    env: { ...process.env, HOME: home, XDG_CONFIG_HOME: path.join(home, ".config") },
    stdio: ["ignore", "ignore", "pipe"], detached: true,
  });
  chrome.stderr.on("data", (chunk) => { log = (log + chunk).slice(-4000); });
  chrome.on("error", (error) => { log += `\n${error.message}`; });

  const port = await until("Chrome DevTools port", async () => {
    const content = await readFile(path.join(profile, "DevToolsActivePort"), "utf8");
    return Number(content.split("\n")[0]) || null;
  });
  const endpoint = `http://127.0.0.1:${port}`;
  const version = await (await fetch(`${endpoint}/json/version`)).json();
  root = await DevTools.connect(version.webSocketDebuggerUrl);

  // Identify by manifest, not by an extension ID derived from a local path.
  const extensionID = await until("Dexo service worker", async () => {
    const targets = await (await fetch(`${endpoint}/json/list`)).json();
    for (const target of targets.filter((entry) => entry.type === "service_worker" && entry.url.endsWith("/background.js"))) {
      const worker = await DevTools.connect(target.webSocketDebuggerUrl);
      try {
        if (await worker.evaluate("chrome.runtime.getManifest().name") === "Dexo Download Manager") {
          return new URL(target.url).host;
        }
      } finally { worker.close(); }
    }
    return null;
  });

  await root.call("Target.createTarget", { url: `chrome-extension://${extensionID}/popup.html` });
  const popupTarget = await until("Dexo popup", async () => {
    const targets = await (await fetch(`${endpoint}/json/list`)).json();
    return targets.find((entry) => entry.type === "page" && entry.url === `chrome-extension://${extensionID}/popup.html`);
  });
  popup = await DevTools.connect(popupTarget.webSocketDebuggerUrl);
  await until("Dexo popup document", async () => (await popup.evaluate("document.title")) === "Dexo");
  assert.equal(await popup.evaluate("(async () => (await chrome.storage.local.get({recentJobs:[],autoHandoff:false})).autoHandoff)()"), false);

  // The isolated profile has no native host. Explicit submission must show an
  // error and must not record a job as queued.
  await popup.evaluate(`(() => {
    document.querySelector("#url").value = "https://example.invalid/dexo-smoke.zip";
    document.querySelector("#link-form").dispatchEvent(new Event("submit", {cancelable: true}));
  })()`);
  const message = await until("native host error in popup", async () => {
    const state = await popup.evaluate(`({text:document.querySelector("#message").textContent,
      error:document.querySelector("#message").classList.contains("error")})`);
    return state.error && state.text ? state.text : null;
  });
  assert.equal(await popup.evaluate("(async () => (await chrome.storage.local.get({recentJobs:[]})).recentJobs.length)()"), 0);
  console.log(`Chrome for Testing loaded Dexo ${extensionID}, opened its popup, and surfaced the missing native host: ${message}`);
} catch (error) {
  console.error(error);
  if (log) console.error(`Chrome stderr (tail):\n${log}`);
  process.exitCode = 1;
} finally {
  popup?.close();
  root?.close();
  if (chrome?.pid) {
    try { process.kill(-chrome.pid, "SIGTERM"); } catch { /* Already exited. */ }
    await delay(300);
    try { process.kill(-chrome.pid, "SIGKILL"); } catch { /* Already exited. */ }
  }
  await rm(temporary, { recursive: true, force: true });
}
