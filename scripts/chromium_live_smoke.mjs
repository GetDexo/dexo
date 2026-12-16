// Live Chrome for Testing smoke. Node 24+ is required for its built-in WebSocket.
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { createServer } from "node:http";
import { connect } from "node:net";
import { access, copyFile, mkdtemp, mkdir, readFile, readdir, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const browserBinary = process.env.CHROME_FOR_TESTING;
if (!browserBinary) throw new Error("Set CHROME_FOR_TESTING to a Chrome for Testing executable.");
if (typeof WebSocket !== "function") throw new Error("Node 24+ with built-in WebSocket is required.");

const extension = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../extensions/chromium");
const repository = path.resolve(extension, "../..");
// The smoke checks the missing-host path before installing an isolated host.
// Avoid sending either request to a user's host if Chrome resolves manifests outside HOME.
for (const manifest of [
  path.join(os.homedir(), "Library/Application Support/Google/Chrome/NativeMessagingHosts/net.getdexo.bridge.json"),
  path.join(os.homedir(), "Library/Application Support/Google/ChromeForTesting/NativeMessagingHosts/net.getdexo.bridge.json"),
  path.join(os.homedir(), ".config/google-chrome/NativeMessagingHosts/net.getdexo.bridge.json"),
  path.join(os.homedir(), ".config/google-chrome-for-testing/NativeMessagingHosts/net.getdexo.bridge.json"),
  path.join(os.homedir(), ".config/chromium/NativeMessagingHosts/net.getdexo.bridge.json"),
]) {
  try { await access(manifest); throw new Error(`Dexo native host is installed at ${manifest}; run this test on a clean CI user.`); }
  catch (error) { if (error.code !== "ENOENT") throw error; }
}

const temporary = await mkdtemp(path.join(os.tmpdir(), "dexo-chromium-smoke-"));
const profile = path.join(temporary, "profile");
const home = path.join(temporary, "home");
const stateDir = path.join(temporary, "state");
const binaries = path.join(temporary, "bin");
await Promise.all([mkdir(home, { recursive: true }), mkdir(binaries, { recursive: true })]);
const moduleCache = spawnSync("go", ["env", "GOMODCACHE"], { encoding: "utf8" }).stdout.trim();
const isolatedEnv = { ...process.env, HOME: home, XDG_CONFIG_HOME: path.join(home, ".config"),
  DEXO_HOME: stateDir, GOMODCACHE: moduleCache };

function build(name, packagePath) {
  const executable = path.join(binaries, name);
  const result = spawnSync("go", ["build", "-o", executable, packagePath], {
    cwd: repository, env: isolatedEnv, encoding: "utf8", timeout: 120000,
  });
  if (result.status !== 0) throw new Error(`Building ${name} failed: ${result.stderr || result.error}`);
  return executable;
}

function run(executable, args) {
  const result = spawnSync(executable, args, { cwd: repository, env: isolatedEnv, encoding: "utf8", timeout: 15000 });
  if (result.status !== 0) throw new Error(`${path.basename(executable)} failed: ${result.stderr || result.stdout || result.error}`);
  return result.stdout.trim();
}

async function assertServicePortFree() {
  await new Promise((resolve, reject) => {
    const socket = connect({ host: "127.0.0.1", port: 39009 });
    socket.setTimeout(500);
    socket.once("connect", () => { socket.destroy(); reject(new Error("Dexo service port 39009 is already occupied; refusing to use an existing service.")); });
    socket.once("error", (error) => { socket.destroy(); error.code === "ECONNREFUSED" ? resolve() : reject(error); });
    socket.once("timeout", () => { socket.destroy(); reject(new Error("Could not confirm Dexo service port is free.")); });
  });
}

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
let service;
let fixture;
let root;
let popup;
let log = "";
try {
  await assertServicePortFree();
  const dxo = build("dxo", "./cmd/dxo");
  const nativeHost = build("dexo-native-host", "./cmd/dexo-native-host");
  const hostInstall = build("dexo-host-install", "./cmd/dexo-host-install");
  fixture = createServer((_request, response) => {
    response.writeHead(200, { "Content-Type": "application/octet-stream", "Content-Length": "18" });
    response.end("dexo smoke fixture");
  });
  await new Promise((resolve) => fixture.listen(0, "127.0.0.1", resolve));
  const fixtureURL = `http://127.0.0.1:${fixture.address().port}/fixture.bin`;
  service = spawn(dxo, ["serve"], { env: isolatedEnv, stdio: ["ignore", "ignore", "pipe"], detached: true });
  service.stderr.on("data", (chunk) => { log = (log + chunk).slice(-4000); });
  const token = await until("isolated Dexo service", async () => {
    const token = (await readFile(path.join(stateDir, "token"), "utf8")).trim();
    const reply = await fetch("http://127.0.0.1:39009/v1/jobs", {
      headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500),
    });
    return reply.ok ? token : null;
  });
  chrome = spawn(browserBinary, [
    "--headless=new", "--disable-gpu", "--disable-background-networking", "--no-proxy-server", "--no-first-run",
    "--no-default-browser-check", `--user-data-dir=${profile}`, "--remote-debugging-port=0",
    `--disable-extensions-except=${extension}`, `--load-extension=${extension}`, "about:blank",
  ], {
    env: isolatedEnv,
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
  console.log(`Chrome for Testing loaded Dexo ${extensionID}; missing host surfaced: ${message}`);

  const manifestPath = run(hostInstall, ["-host", nativeHost, "-chrome-id", extensionID]);
  assert.match(manifestPath, /net\.getdexo\.bridge\.json/);
  assert.match(manifestPath, new RegExp(home.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
  const installedManifest = manifestPath.replace(/^chrome:\s*/, "");
  const cftRelative = process.platform === "darwin"
    ? "Library/Application Support/Google/ChromeForTesting/NativeMessagingHosts/net.getdexo.bridge.json"
    : ".config/google-chrome-for-testing/NativeMessagingHosts/net.getdexo.bridge.json";
  for (const destination of [path.join(home, cftRelative), path.join(profile, "NativeMessagingHosts/net.getdexo.bridge.json")]) {
    await mkdir(path.dirname(destination), { recursive: true });
    await copyFile(installedManifest, destination);
  }
  await popup.evaluate(`(() => {
    document.querySelector("#url").value = ${JSON.stringify(fixtureURL)};
    document.querySelector("#link-form").dispatchEvent(new Event("submit", {cancelable: true}));
  })()`);
  const job = await until("queued native-host job", async () => {
    const { recentJobs } = await popup.evaluate("(async () => await chrome.storage.local.get({recentJobs:[]}))()");
    return recentJobs?.[0]?.url === fixtureURL ? recentJobs[0] : null;
  });
  assert.match(job.id, /^[0-9a-f]{12}$/);
  const downloaded = await until("Dexo fixture download", async () => {
    const names = await readdir(path.join(home, "Downloads"));
    const name = names.find((entry) => entry.startsWith("fixture-dexo-") && entry.endsWith(".bin"));
    if (!name) return null;
    const file = path.join(home, "Downloads", name);
    return (await readFile(file, "utf8")) === "dexo smoke fixture" ? file : null;
  });
  assert.ok(downloaded.startsWith(path.join(home, "Downloads")));
  await until("completed Dexo job status", async () => {
    const reply = await fetch(`http://127.0.0.1:39009/v1/jobs/${job.id}`, {
      headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500),
    });
    const state = await reply.json();
    return state.state === "completed";
  });
  await popup.evaluate('document.querySelector("#refresh").click()');
  await until("completed status in browser popup", async () => {
    const { recentJobs } = await popup.evaluate("(async () => await chrome.storage.local.get({recentJobs:[]}))()");
    return recentJobs?.[0]?.id === job.id && recentJobs[0].state === "completed";
  });
  console.log(`Native host queued Dexo job ${job.id}; Dexo downloaded the local HTTP fixture and popup refreshed its completed status.`);
} catch (error) {
  console.error(error);
  if (log) console.error(`Smoke process stderr (tail):\n${log}`);
  process.exitCode = 1;
} finally {
  popup?.close();
  root?.close();
  if (chrome?.pid) {
    try { process.kill(-chrome.pid, "SIGTERM"); } catch { /* Already exited. */ }
    await delay(300);
    try { process.kill(-chrome.pid, "SIGKILL"); } catch { /* Already exited. */ }
  }
  if (service?.pid) {
    try { process.kill(-service.pid, "SIGTERM"); } catch { /* Already exited. */ }
    await delay(300);
    try { process.kill(-service.pid, "SIGKILL"); } catch { /* Already exited. */ }
  }
  if (fixture) await new Promise((resolve) => fixture.close(resolve));
  await rm(temporary, { recursive: true, force: true });
}
