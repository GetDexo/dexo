// Live Chromium-family smoke. Node 24+ is required for its built-in WebSocket.
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { createServer } from "node:http";
import { connect } from "node:net";
import { access, copyFile, cp, mkdtemp, mkdir, readFile, readdir, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const edgeMode = Boolean(process.env.EDGE_BINARY);
if (edgeMode && process.env.CHROME_FOR_TESTING) throw new Error("Set only EDGE_BINARY or CHROME_FOR_TESTING.");
const browserBinary = process.env.EDGE_BINARY || process.env.CHROME_FOR_TESTING;
if (!browserBinary) throw new Error("Set EDGE_BINARY to an Edge executable or CHROME_FOR_TESTING to a Chrome for Testing executable.");
const browserName = edgeMode ? "Microsoft Edge" : "Chrome for Testing";
const browserFlag = edgeMode ? "-edge-id" : "-chrome-id";
await access(browserBinary);
if (typeof WebSocket !== "function") throw new Error("Node 24+ with built-in WebSocket is required.");

const sourceExtension = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../extensions/chromium");
const repository = path.resolve(sourceExtension, "../..");
const extensionArchive = process.env.DEXO_EXTENSION_ARCHIVE;
const captureQueue = process.argv.includes("--capture-store-assets");
const capturePopupOnly = process.argv.includes("--capture-popup-only");
const promptDownloadPermission = process.argv.includes("--prompt-download-permission");
const testCollectedLinks = process.argv.includes("--test-collected-links");
const captureStoreAssets = captureQueue || capturePopupOnly;
if (edgeMode && captureStoreAssets) throw new Error("Store screenshot capture is supported only with Chrome for Testing.");
if (extensionArchive && captureStoreAssets) throw new Error("Package smoke cannot capture store assets.");
if (promptDownloadPermission && (!extensionArchive || captureStoreAssets || !process.env.DISPLAY)) {
  throw new Error("Browser permission prompt smoke requires an unmodified extension ZIP and a graphical X11 display.");
}
if (extensionArchive && (process.platform === "win32" || !path.isAbsolute(extensionArchive))) {
  throw new Error("DEXO_EXTENSION_ARCHIVE requires an absolute ZIP path on macOS or Linux.");
}
if (testCollectedLinks && (!extensionArchive || promptDownloadPermission || captureStoreAssets)) {
  throw new Error("--test-collected-links requires DEXO_EXTENSION_ARCHIVE and cannot be combined with another smoke mode.");
}
if ((captureQueue && capturePopupOnly) || process.argv.some((argument) => argument.startsWith("--") && !["--capture-store-assets", "--capture-popup-only", "--prompt-download-permission", "--test-collected-links"].includes(argument))) {
  throw new Error("Choose --capture-store-assets, --capture-popup-only, --prompt-download-permission, or --test-collected-links.");
}
// The smoke checks the missing-host path before installing an isolated host.
// Avoid sending either request to a user's host if the browser resolves manifests outside HOME.
for (const manifest of [
  ...(edgeMode ? [
    path.join(os.homedir(), "Library/Application Support/Microsoft Edge/NativeMessagingHosts/net.getdexo.bridge.json"),
    path.join(os.homedir(), ".config/microsoft-edge/NativeMessagingHosts/net.getdexo.bridge.json"),
  ] : [
    path.join(os.homedir(), "Library/Application Support/Google/Chrome/NativeMessagingHosts/net.getdexo.bridge.json"),
    path.join(os.homedir(), "Library/Application Support/Google/ChromeForTesting/NativeMessagingHosts/net.getdexo.bridge.json"),
    path.join(os.homedir(), ".config/google-chrome/NativeMessagingHosts/net.getdexo.bridge.json"),
    path.join(os.homedir(), ".config/google-chrome-for-testing/NativeMessagingHosts/net.getdexo.bridge.json"),
    path.join(os.homedir(), ".config/chromium/NativeMessagingHosts/net.getdexo.bridge.json"),
  ]),
]) {
  try { await access(manifest); throw new Error(`Dexo native host is installed at ${manifest}; run this test on a clean CI user.`); }
  catch (error) { if (error.code !== "ENOENT") throw error; }
}

const temporary = await mkdtemp(path.join(os.tmpdir(), "dexo-chromium-smoke-"));
const profile = path.join(temporary, "profile");
const home = path.join(temporary, "home");
const stateDir = path.join(temporary, "state");
const binaries = path.join(temporary, "bin");
const extension = path.join(temporary, "extension");
await Promise.all([mkdir(home, { recursive: true }), mkdir(binaries, { recursive: true })]);
const moduleCache = spawnSync("go", ["env", "GOMODCACHE"], { encoding: "utf8" }).stdout.trim();
const isolatedEnv = { ...process.env, HOME: home, XDG_CONFIG_HOME: path.join(home, ".config"),
  DEXO_HOME: stateDir, GOMODCACHE: moduleCache };
if (edgeMode && process.platform === "darwin") isolatedEnv.CFFIXED_USER_HOME = home;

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
async function captureScreenshot(devtools, destination) {
  await devtools.call("Emulation.setDeviceMetricsOverride", { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false });
  const { data } = await devtools.call("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
  const image = Buffer.from(data, "base64");
  assert.equal(image.subarray(0, 8).toString("hex"), "89504e470d0a1a0a");
  assert.equal(image.readUInt32BE(16), 1280);
  assert.equal(image.readUInt32BE(20), 800);
  await writeFile(destination, image);
}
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
  if (extensionArchive) {
    await mkdir(extension);
    const unpack = spawnSync("unzip", ["-q", extensionArchive, "-d", extension], { encoding: "utf8", timeout: 15000 });
    if (unpack.status !== 0) throw new Error(`Extracting extension archive failed: ${unpack.stderr || unpack.error}`);
  } else await cp(sourceExtension, extension, { recursive: true });
  const manifestPath = path.join(extension, "manifest.json");
  const manifest = JSON.parse(await readFile(manifestPath, "utf8"));
  // Headless Chrome cannot accept the optional-permission prompt or grant
  // activeTab through a CDP-opened popup. The normal package handoff smoke
  // keeps the uploaded ZIP unchanged. The separate collected-links mode uses
  // that ZIP's scripts but grants only this disposable fixture origin in its
  // unpacked manifest copy, without changing the public archive.
  if (!extensionArchive) {
    manifest.permissions.push("downloads");
    manifest.optional_permissions = manifest.optional_permissions.filter((permission) => permission !== "downloads");
    // Source-only smoke grants the local fixture origin to exercise the
    // scripting path without a toolbar gesture in a headless CDP session.
    manifest.host_permissions = ["http://127.0.0.1/*"];
    await writeFile(manifestPath, JSON.stringify(manifest));
  } else {
    assert.ok(manifest.optional_permissions?.includes("downloads"));
    assert.ok(!manifest.permissions.includes("downloads"));
    if (testCollectedLinks) {
      assert.ok(!manifest.host_permissions?.length, "public archive should not request persistent host access");
      manifest.host_permissions = ["http://127.0.0.1/*"];
      await writeFile(manifestPath, JSON.stringify(manifest));
      console.log(`${browserName} collected-links smoke uses the verified archive's scripts with a fixture-only host grant in a disposable manifest copy.`);
    }
  }
  const dxo = build("dxo", "./cmd/dxo");
  const nativeHost = build("dexo-native-host", "./cmd/dexo-native-host");
  const hostInstall = build("dexo-host-install", "./cmd/dexo-host-install");
  const browserBody = Buffer.alloc(2 * 1024 * 1024, 0x64);
  fixture = createServer((request, response) => {
    if (request.url === "/page") {
      response.writeHead(200, { "Content-Type": "text/html" });
      response.end('<a id="fixture" href="/browser.bin">Download browser fixture</a><a id="bulk" href="/fixture.bin?bulk=1">Bulk fixture</a><a id="skip" href="/fixture.bin?bulk=2">Do not queue</a>');
      return;
    }
    if (request.url === "/browser.bin") response.setHeader("Content-Disposition", 'attachment; filename="browser-fixture.bin"');
    response.writeHead(200, { "Content-Type": "application/octet-stream", "Content-Length": request.url === "/browser.bin" ? browserBody.length : 18 });
    const browserAgent = request.headers["user-agent"] || "";
    if (request.url === "/browser.bin" && (/HeadlessChrome/.test(browserAgent) || (promptDownloadPermission && /Chrome\//.test(browserAgent)))) {
      // Keep the browser download in progress while the native host confirms
      // queueing. Dexo's own HTTP request receives the same bytes immediately.
      response.write(browserBody.subarray(0, 128 * 1024));
      const timer = setTimeout(() => response.end(browserBody.subarray(128 * 1024)), 30000);
      response.once("close", () => clearTimeout(timer));
    } else response.end(request.url === "/browser.bin" ? browserBody : "dexo smoke fixture");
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
    ...(promptDownloadPermission ? ["--window-size=1280,800"] : ["--headless=new"]),
    "--disable-gpu", "--disable-background-networking", "--no-proxy-server", "--use-mock-keychain", "--no-first-run",
    ...(process.env.DEXO_CHROME_NO_SANDBOX === "1" ? ["--no-sandbox"] : []),
    "--no-default-browser-check", `--user-data-dir=${profile}`, "--remote-debugging-port=0",
    `--disable-extensions-except=${extension}`, `--load-extension=${extension}`, "about:blank",
  ], {
    env: isolatedEnv,
    stdio: ["ignore", "ignore", "pipe"], detached: true,
  });
  chrome.stderr.on("data", (chunk) => { log = (log + chunk).slice(-4000); });
  chrome.on("error", (error) => { log += `\n${error.message}`; });

  const port = await until(`${browserName} DevTools port`, async () => {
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
  // The title is parsed before popup.js attaches its submit handler. A fresh
  // Chrome for Testing process can expose the target while scripts still load.
  await until("Dexo popup scripts", async () => (await popup.evaluate("document.readyState")) === "complete");
  assert.equal(await popup.evaluate("document.title"), "Dexo");
  assert.equal(await popup.evaluate("(async () => (await chrome.storage.local.get({recentJobs:[],autoHandoff:false})).autoHandoff)()"), false);
  if (!extensionArchive) {
    try {
      await until("native host setup panel", async () => popup.evaluate(`(() => {
        const panel = document.querySelector("#connection-setup");
        return panel && !panel.hidden && document.querySelector("#extension-id").textContent === ${JSON.stringify(extensionID)};
      })()`));
    } catch (error) {
      const state = await popup.evaluate(`({ panel: document.querySelector("#connection-setup")?.hidden,
        id: document.querySelector("#extension-id")?.textContent,
        status: document.querySelector("#connection-status")?.textContent })`);
      throw new Error(`${error.message}: ${JSON.stringify(state)}`);
    }
  }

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
  console.log(`${browserName} loaded Dexo ${extensionID}; missing host surfaced: ${message}`);

  const hostManifestPath = run(hostInstall, ["-host", nativeHost, browserFlag, extensionID]);
  assert.match(hostManifestPath, /net\.getdexo\.bridge\.json/);
  assert.match(hostManifestPath, new RegExp(home.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")));
  const installedManifest = hostManifestPath.replace(new RegExp(`^${edgeMode ? "edge" : "chrome"}:\\s*`), "");
  const browserRelative = process.platform === "darwin"
    ? (edgeMode ? "Library/Application Support/Microsoft Edge/NativeMessagingHosts/net.getdexo.bridge.json" : "Library/Application Support/Google/ChromeForTesting/NativeMessagingHosts/net.getdexo.bridge.json")
    : (edgeMode ? ".config/microsoft-edge/NativeMessagingHosts/net.getdexo.bridge.json" : ".config/google-chrome-for-testing/NativeMessagingHosts/net.getdexo.bridge.json");
  for (const destination of [path.join(home, browserRelative), path.join(profile, "NativeMessagingHosts/net.getdexo.bridge.json")]) {
    if (destination === installedManifest) continue;
    await mkdir(path.dirname(destination), { recursive: true });
    await copyFile(installedManifest, destination);
  }
  await popup.evaluate(`(() => {
    document.querySelector("#url").value = ${JSON.stringify(fixtureURL)};
    document.querySelector("#link-form button").focus();
    document.querySelector("#link-form").dispatchEvent(new Event("submit", {cancelable: true}));
  })()`);
  const job = await until("queued native-host job", async () => {
    const { recentJobs } = await popup.evaluate("(async () => await chrome.storage.local.get({recentJobs:[]}))()");
    return recentJobs?.[0]?.url === fixtureURL ? recentJobs[0] : null;
  });
  assert.match(job.id, /^[0-9a-f]{12}$/);
  await until("submit button focus restored after native handoff", async () =>
    popup.evaluate('document.activeElement === document.querySelector("#link-form button")'));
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
  if (!extensionArchive) assert.equal(await popup.evaluate('document.querySelector("#connection-setup").hidden'), true);

  if ((!extensionArchive || testCollectedLinks) && !captureStoreAssets) {
    const pageTarget = await root.call("Target.createTarget", { url: `http://127.0.0.1:${fixture.address().port}/page` });
    await root.call("Target.activateTarget", { targetId: pageTarget.targetId });
    await popup.evaluate('document.querySelector("#collect-links").click()');
    await until("collected page links", async () => popup.evaluate('document.querySelectorAll("#collected-links input").length === 3'));
    assert.equal(await popup.evaluate('document.querySelector("#links-panel").hidden'), false);
    await popup.evaluate(`(() => {
      document.querySelectorAll("#collected-links input")[1].click();
      document.querySelector("#add-selected-links").click();
    })()`);
    const bulkURL = `${fixtureURL}?bulk=1`;
    const bulkJob = await until("selected page link queued", async () => {
      const { recentJobs } = await popup.evaluate('(async () => await chrome.storage.local.get({recentJobs:[]}))()');
      return recentJobs?.find((entry) => entry.url === bulkURL);
    });
    assert.match(bulkJob.id, /^[0-9a-f]{12}$/);
    assert.equal(await popup.evaluate(`(async () => (await chrome.storage.local.get({recentJobs:[]})).recentJobs.some(entry => entry.url === ${JSON.stringify(`${fixtureURL}?bulk=2`)}))()`), false);
    const bulkState = await until("selected page-link job completed", async () => {
      const reply = await fetch(`http://127.0.0.1:39009/v1/jobs/${bulkJob.id}`, {
        headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500),
      });
      if (!reply.ok) return false;
      const state = await reply.json();
      return state.state === "completed" && state.url === bulkURL ? state : false;
    });
    assert.equal(await readFile(bulkState.output, "utf8"), "dexo smoke fixture");
    const queue = await fetch("http://127.0.0.1:39009/v1/jobs?all=true", {
      headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500),
    });
    assert.equal(queue.status, 200);
    assert.equal((await queue.json()).some((entry) => entry.url === `${fixtureURL}?bulk=2`), false);
    console.log(`Explicit page-link collection queued only selected fixture ${bulkJob.id}.`);
  }

  if (!captureStoreAssets) {
    const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Dexo";
    await popup.evaluate(`(() => {
      document.querySelector("#url").value = ${JSON.stringify(magnet)};
      document.querySelector("#link-form").dispatchEvent(new Event("submit", {cancelable: true}));
    })()`);
    const torrent = await until("pasted magnet queued as torrent", async () => {
      const { recentJobs } = await popup.evaluate("(async () => await chrome.storage.local.get({recentJobs:[]}))()");
      return recentJobs?.[0]?.url === magnet && recentJobs[0].kind === "Torrent" ? recentJobs[0] : null;
    });
    const torrentResponse = await fetch(`http://127.0.0.1:39009/v1/jobs/${torrent.id}`, {
      headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500),
    });
    assert.equal(torrentResponse.status, 200);
    assert.equal((await torrentResponse.json()).type, "torrent");
    console.log(`Pasted magnet queued torrent job ${torrent.id} through the real ${browserName} popup.`);
  }

  if (captureStoreAssets) {
    const assets = path.join(repository, "store/assets");
    await mkdir(assets, { recursive: true });
    // Populate the real queue through the extension, rather than editing DOM
    // or painting synthetic jobs into a marketplace image.
    for (const sample of [2, 3]) {
      const url = `${fixtureURL}?sample=${sample}`;
      await popup.evaluate(`(() => {
        document.querySelector("#url").value = ${JSON.stringify(url)};
        document.querySelector("#link-form").dispatchEvent(new Event("submit", {cancelable: true}));
      })()`);
      const queued = await until(`fixture ${sample} queued`, async () => {
        const { recentJobs } = await popup.evaluate("(async () => await chrome.storage.local.get({recentJobs:[]}))()");
        return recentJobs?.[0]?.url === url ? recentJobs[0] : null;
      });
      await until(`fixture ${sample} completed`, async () => {
        const reply = await fetch(`http://127.0.0.1:39009/v1/jobs/${queued.id}`, {
          headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500),
        });
        return (await reply.json()).state === "completed";
      });
    }
    await popup.evaluate('document.querySelector("#refresh").click()');
    await until("three completed popup jobs", async () => popup.evaluate('(async () => (await chrome.storage.local.get({recentJobs:[]})).recentJobs.filter(job => job.state === "completed").length >= 3)()'));
    for (const [theme, filename] of [
      ["dark", "chrome-extension-popup-1280x800.png"],
      ["light", "chrome-extension-popup-light-1280x800.png"],
    ]) {
      for (let attempt = 0; attempt < 3; attempt++) {
        if (await popup.evaluate('document.documentElement.getAttribute("data-theme")') === theme) break;
        await popup.evaluate('document.querySelector("#theme-toggle").click()');
        await until(`saved popup theme`, async () => popup.evaluate(`(async () =>
          (await chrome.storage.local.get({theme:"system"})).theme ===
          (document.documentElement.getAttribute("data-theme") || "system"))()`));
      }
      assert.equal(await popup.evaluate('document.documentElement.getAttribute("data-theme")'), theme);
      // Submitting the third fixture leaves its button focused and can scroll
      // the popup past the brand. Store captures should show the top of the
      // actual extension, not a synthetic crop of its middle.
      await popup.evaluate('document.activeElement?.blur(); window.scrollTo(0, 0); document.scrollingElement.scrollTop = 0');
      assert.equal(await popup.evaluate('document.scrollingElement.scrollTop'), 0);
      await captureScreenshot(popup, path.join(assets, filename));
    }
    const linksTarget = await root.call("Target.createTarget", { url: `http://127.0.0.1:${fixture.address().port}/page` });
    await root.call("Target.activateTarget", { targetId: linksTarget.targetId });
    await popup.evaluate('document.querySelector("#collect-links").click()');
    await until("store screenshot page links", async () => popup.evaluate('document.querySelectorAll("#collected-links input").length === 3'));
    await popup.evaluate(`(() => {
      document.querySelectorAll("#collected-links input")[1].click();
      document.activeElement?.blur();
      window.scrollTo(0, 0);
      document.scrollingElement.scrollTop = 0;
    })()`);
    await captureScreenshot(popup, path.join(assets, "chrome-collect-links-1280x800.png"));
    if (captureQueue) {
      popup.close(); popup = null;
      root.close(); root = null;
      const chromeGroup = chrome.pid;
      process.kill(-chromeGroup, "SIGTERM");
      await new Promise((resolve) => chrome.once("exit", resolve));
      try { process.kill(-chromeGroup, "SIGKILL"); } catch { /* Group already exited. */ }
      await delay(500);
      chrome = null;

      // macOS Chrome for Testing delegates a second invocation to a running
      // instance, so close the extension browser before launching the UI capture.
      const bootstrap = await fetch("http://127.0.0.1:39009/v1/ui/bootstrap", {
        method: "POST", headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(5000),
      });
      assert.equal(bootstrap.status, 200);
      const { code } = await bootstrap.json();
      assert.match(code, /^[a-f0-9]{64}$/);
      const uiURL = `http://127.0.0.1:39009/ui/#code=${code}`;
      const fullQueue = path.join(temporary, "chrome-dexo-queue-full.png");
      const screenshot = spawnSync(browserBinary, [
        "--headless=new", "--disable-gpu", "--disable-background-networking", "--no-proxy-server", "--use-mock-keychain",
        "--no-first-run", "--no-default-browser-check", `--user-data-dir=${path.join(temporary, "ui-profile")}`,
        "--window-size=1280,3100", "--virtual-time-budget=5000", `--screenshot=${fullQueue}`, "--dump-dom", uiURL,
      ], { env: isolatedEnv, encoding: "utf8", timeout: 30000 });
      if (screenshot.status !== 0) throw new Error(`Chrome UI screenshot failed: ${screenshot.stderr || screenshot.error}`);
      assert.match(screenshot.stdout, /fixture-dexo-/);
      assert.ok([...screenshot.stdout.matchAll(/badge completed/g)].length >= 3, "real UI should show all three completed jobs");
      const queueScreenshot = path.join(assets, "chrome-dexo-queue-1280x800.png");
      const crop = spawnSync("magick", [fullQueue, "-crop", "1280x800+0+2270", "+repage", queueScreenshot], { encoding: "utf8", timeout: 15000 });
      if (crop.status !== 0) throw new Error(`Cropping real queue screenshot failed; install ImageMagick: ${crop.stderr || crop.error}`);
      const cropped = await readFile(queueScreenshot);
      assert.equal(cropped.readUInt32BE(16), 1280);
      assert.equal(cropped.readUInt32BE(20), 800);
      console.log(`Captured actual Chrome popup and Dexo queue screenshots in ${assets}.`);
    } else {
      console.log(`Captured actual Chrome popup screenshot in ${assets}.`);
    }
  } else if (!extensionArchive || promptDownloadPermission) {

  // Probe a real page-owned browser download after an explicit opt-in.
  if (promptDownloadPermission) {
    assert.equal(await popup.evaluate('(async () => await new Promise(resolve => chrome.permissions.contains({permissions:["downloads"]}, resolve)))()'), false);
    await root.call("Target.activateTarget", { targetId: popupTarget.id });
    await popup.evaluate('document.querySelector("#auto-handoff").click()');
    await until(`pending ${browserName} Downloads permission prompt`, async () => popup.evaluate(`(async () =>
      document.querySelector("#auto-handoff").disabled &&
      !(await new Promise(resolve => chrome.permissions.contains({permissions:["downloads"]}, resolve))) &&
      !(await chrome.storage.local.get({autoHandoff:false})).autoHandoff)()`));
    await delay(300);
    const screenshot = process.env.DEXO_PERMISSION_SCREENSHOT;
    if (screenshot) {
      const capture = spawnSync("import", ["-window", "root", "-silent", screenshot], { encoding: "utf8", timeout: 10000 });
      if (capture.status !== 0) throw new Error(`Capturing ${browserName} permission prompt failed: ${capture.stderr || capture.error}`);
    }
    const windows = spawnSync("xdotool", ["search", "--onlyvisible", "--pid", String(chrome.pid)], { encoding: "utf8", timeout: 5000 });
    const windowID = windows.stdout.trim().split(/\s+/).filter(Boolean)[0];
    if (windows.status !== 0 || !windowID) throw new Error(`Could not find ${browserName}'s disposable X11 window: ${windows.stderr || windows.error}`);
    console.log(`${browserName} X11 window ${windowID}; screen ${spawnSync("xdpyinfo", [], { encoding: "utf8", timeout: 5000 }).stdout?.match(/dimensions:\s+[^\n]+/)?.[0] || "unknown"}`);
    // The Xvfb screen is fixed at 1280x800. Chromium focuses Deny by default,
    // and keyboard Tab does not reliably move to Allow in its browser-owned
    // modal. The actual Edge and Chrome for Testing screenshots show their
    // Allow buttons at different positions in this fixed-size screen.
    const [allowX, allowY] = edgeMode ? [827, 290] : [818, 266];
    const accept = spawnSync("xdotool", ["windowfocus", "--sync", windowID, "mousemove", "--sync", String(allowX), String(allowY), "click", "1"], { encoding: "utf8", timeout: 5000 });
    if (accept.status !== 0) throw new Error(`Could not accept ${browserName}'s permission prompt: ${accept.stderr || accept.error}`);
    // The first pointer event only activates the browser-owned permission
    // modal under Xvfb; a second click presses the now-hovered Allow button.
    await delay(200);
    const confirm = spawnSync("xdotool", ["click", "1"], { encoding: "utf8", timeout: 5000 });
    if (confirm.status !== 0) throw new Error(`Could not confirm ${browserName}'s permission prompt: ${confirm.stderr || confirm.error}`);
    console.log(`${browserName} prompt click: active window ${spawnSync("xdotool", ["getactivewindow"], { encoding: "utf8", timeout: 5000 }).stdout.trim()}, ${spawnSync("xdotool", ["getmouselocation"], { encoding: "utf8", timeout: 5000 }).stdout.trim()}`);
    await delay(300);
    if (screenshot) {
      const after = screenshot.replace(/\.png$/, "-after.png");
      const capture = spawnSync("import", ["-window", "root", "-silent", after], { encoding: "utf8", timeout: 10000 });
      if (capture.status !== 0) throw new Error(`Capturing ${browserName} permission result failed: ${capture.stderr || capture.error}`);
    }
  } else {
    await popup.evaluate('document.querySelector("#auto-handoff").click()');
  }
  const optIn = await until("downloads opt-in", async () => { const state = await popup.evaluate(`(async () => ({
    enabled:(await chrome.storage.local.get({autoHandoff:false})).autoHandoff,
    permission:await new Promise(resolve => chrome.permissions.contains({permissions:["downloads"]}, resolve)),
  }))()`); return state.enabled && state.permission ? state : null; });
  assert.deepEqual(optIn, { enabled: true, permission: true });
  const browserDownloads = path.join(temporary, "browser-downloads");
  await mkdir(browserDownloads);
  await root.call("Browser.setDownloadBehavior", { behavior: "allow", downloadPath: browserDownloads, eventsEnabled: true });
  const downloadPage = `http://127.0.0.1:${fixture.address().port}/page`;
  await root.call("Target.createTarget", {url:downloadPage});
  const browserTarget = await until("browser download page", async () => {
    const targets = await (await fetch(`${endpoint}/json/list`)).json();
    return targets.find((entry) => entry.type === "page" && entry.url === downloadPage);
  });
  const browserPage = await DevTools.connect(browserTarget.webSocketDebuggerUrl);
  await until("fixture link", async () => browserPage.evaluate('Boolean(document.querySelector("#fixture"))'));
  await browserPage.evaluate('document.querySelector("#fixture").click()');
  const browserURL = `http://127.0.0.1:${fixture.address().port}/browser.bin`;
  const handedOff = await until("browser download handoff", async () => {
    const { recentJobs } = await popup.evaluate("(async () => await chrome.storage.local.get({recentJobs:[]}))()");
    return recentJobs?.find((entry) => entry.url === browserURL) || null;
  });
  assert.match(handedOff.id, /^[0-9a-f]{12}$/);
  const canceled = await until("browser download cancellation", async () => {
    const downloads = await popup.evaluate('(async () => await new Promise(resolve => chrome.downloads.search({}, resolve)))()');
    return downloads?.find((entry) => entry.url === browserURL && entry.state === "interrupted") || null;
  }).catch(async (error) => {
    console.log("Download diagnostic:", await popup.evaluate(`(async () => ({
      downloads:await new Promise(resolve => chrome.downloads.search({}, resolve)),
      title:await new Promise(resolve => chrome.action.getTitle({}, resolve)),
      jobs:(await chrome.storage.local.get({recentJobs:[]})).recentJobs
    }))()`));
    throw error;
  });
  assert.equal(canceled.error, "USER_CANCELED");
  await until("completed browser-handoff Dexo job", async () => {
    const reply = await fetch(`http://127.0.0.1:39009/v1/jobs/${handedOff.id}`, {
      headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500),
    });
    return (await reply.json()).state === "completed";
  });
  const handoffFiles = await readdir(path.join(home, "Downloads"));
  const handoffFile = handoffFiles.find((name) => name.startsWith("browser-dexo-") && name.endsWith(".bin"));
  assert.ok(handoffFile, "Dexo should write the browser handoff fixture");
  assert.deepEqual(await readFile(path.join(home, "Downloads", handoffFile)), Buffer.alloc(2 * 1024 * 1024, 0x64));
  assert.equal((await readdir(browserDownloads)).some((name) => name === "browser-fixture.bin"), false);
  console.log(`Opt-in browser download ${canceled.id} was canceled after Dexo queued ${handedOff.id}; Dexo completed the fixture.`);
  browserPage.close();
  } else {
    if (testCollectedLinks) {
      console.log(`${browserName} public-archive scripts passed explicit handoff and selected-link collection with fixture-only host access; optional Downloads permission remains ungranted.`);
    } else {
      console.log(`Unmodified ${browserName} extension archive passed explicit native-host handoff; optional Downloads permission remains ungranted.`);
    }
  }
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
