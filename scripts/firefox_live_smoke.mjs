// Optional real Firefox smoke. Requires FIREFOX_BINARY and GECKODRIVER; uses
// only a disposable profile, HOME, native-host registration, and Dexo state.
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { createServer } from "node:http";
import { connect } from "node:net";
import { access, mkdtemp, mkdir, readFile, readdir, rm, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const firefox = process.env.FIREFOX_BINARY;
const geckodriver = process.env.GECKODRIVER;
const extensionArchive = process.env.DEXO_EXTENSION_ARCHIVE;
if (!firefox || !geckodriver) throw new Error("Set FIREFOX_BINARY and GECKODRIVER to executable paths.");
if (extensionArchive && (!path.isAbsolute(extensionArchive) || path.extname(extensionArchive).toLowerCase() !== ".xpi")) {
  throw new Error("DEXO_EXTENSION_ARCHIVE must be an absolute path to a Firefox XPI.");
}
const captureStoreAsset = process.argv.includes("--capture-store-asset");
const testDownloadHandoff = process.argv.includes("--test-download-handoff");
const testFirstRun = process.argv.includes("--test-first-run");
if ([captureStoreAsset, testDownloadHandoff, testFirstRun].filter(Boolean).length > 1) throw new Error("Choose one Firefox smoke mode.");
if (process.argv.some((argument) => argument.startsWith("--") && !["--capture-store-asset", "--test-download-handoff", "--test-first-run"].includes(argument))) {
  throw new Error("Only --capture-store-asset, --test-download-handoff, and --test-first-run are supported.");
}
const repo = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
async function until(label, check, timeout = 30000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    try { const value = await check(); if (value) return value; } catch { /* Starting. */ }
    await delay(100);
  }
  throw new Error(`Timed out waiting for ${label}`);
}
async function freePort() {
  const server = createServer();
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  const port = server.address().port;
  await new Promise((resolve) => server.close(resolve));
  return port;
}
async function assertDexoPortFree() {
  await new Promise((resolve, reject) => {
    const socket = connect({ host: "127.0.0.1", port: 39009 });
    socket.setTimeout(500);
    socket.once("connect", () => { socket.destroy(); reject(new Error("Dexo port 39009 is occupied; refusing to use a real service")); });
    socket.once("error", (error) => { socket.destroy(); error.code === "ECONNREFUSED" ? resolve() : reject(error); });
    socket.once("timeout", () => { socket.destroy(); reject(new Error("Could not confirm Dexo port is free")); });
  });
}
function run(binary, args, env, timeout = 120000) {
  const result = spawnSync(binary, args, { cwd: repo, env, encoding: "utf8", timeout });
  if (result.status !== 0) throw new Error(`${binary} ${args.join(" ")}: ${result.stderr || result.stdout || result.error}`);
  return result.stdout.trim();
}

await assertDexoPortFree();
await Promise.all([access(firefox), access(geckodriver), ...(extensionArchive ? [access(extensionArchive)] : [])]);
console.log("[firefox-live] Browser and driver present; preparing disposable profile and binaries");
const temp = await mkdtemp(path.join(os.tmpdir(), "dexo-firefox-live-"));
const home = path.join(temp, "home");
const state = path.join(temp, "state");
const bin = path.join(temp, "bin");
const profiles = path.join(temp, "profiles");
const roaming = path.join(home, "AppData", "Roaming");
const localAppData = path.join(home, "AppData", "Local");
await Promise.all([mkdir(home, { recursive: true }), mkdir(bin), mkdir(profiles),
  ...(process.platform === "win32" ? [mkdir(roaming, { recursive: true }), mkdir(localAppData, { recursive: true })] : [])]);
const moduleCache = run("go", ["env", "GOMODCACHE"], process.env);
const env = { ...process.env, HOME: home, CFFIXED_USER_HOME: home,
  XDG_CONFIG_HOME: path.join(home, ".config"), DEXO_HOME: state,
  GOMODCACHE: moduleCache, GOCACHE: path.join(temp, "go-cache"), MOZ_HEADLESS: "1", MOZ_NO_REMOTE: "1",
  ...(process.platform === "win32" ? { USERPROFILE: home, APPDATA: roaming, LOCALAPPDATA: localAppData } : {}) };
const executable = (name) => path.join(bin, name + (process.platform === "win32" ? ".exe" : ""));
let service, driver, fixture, sessionID, hostRegistered = false;
let driverLog = "";
try {
  for (const [name, packagePath] of [["dxo", "./cmd/dxo"], ["dexo-native-host", "./cmd/dexo-native-host"], ["dexo-host-install", "./cmd/dexo-host-install"]]) {
    run("go", ["build", "-o", executable(name), packagePath], env);
  }
  console.log("[firefox-live] Dexo binaries built");
  if (!testFirstRun) {
    run(executable("dexo-host-install"), ["-host", executable("dexo-native-host"), "-firefox"], env);
    hostRegistered = true;
  }
  if (!extensionArchive) run("python3", ["scripts/package_extensions.py", "--output", temp], env);
  const xpi = extensionArchive || path.join(temp, "dexo-firefox.xpi");
  const xpiSHA256 = createHash("sha256").update(await readFile(xpi)).digest("hex");
  console.log(`[firefox-live] XPI ready, SHA-256 ${xpiSHA256}`);
  const body = Buffer.from("Dexo real Firefox native handoff\n");
  const browserBody = Buffer.alloc(512 * 1024);
  for (let index = 0; index < browserBody.length; index++) browserBody[index] = index % 251;
  fixture = createServer((request, response) => {
    if (request.url === "/page") {
      response.writeHead(200, { "Content-Type": "text/html" });
      response.end('<a id="fixture" href="/browser.bin">Download browser fixture</a>');
      return;
    }
    const browserDownload = request.url === "/browser.bin";
    const content = browserDownload ? browserBody : body;
    if (browserDownload) response.setHeader("Content-Disposition", 'attachment; filename="browser-fixture.bin"');
    response.writeHead(200, { "Content-Type": "application/octet-stream", "Content-Length": content.length });
    if (browserDownload && /Firefox\//.test(request.headers["user-agent"] || "")) {
      // Leave Firefox's own copy in progress until Dexo accepts the URL.
      response.write(content.subarray(0, 128 * 1024));
      const timer = setTimeout(() => response.end(content.subarray(128 * 1024)), 30000);
      response.once("close", () => clearTimeout(timer));
    } else response.end(content);
  });
  await new Promise((resolve) => fixture.listen(0, "127.0.0.1", resolve));
  const url = `http://127.0.0.1:${fixture.address().port}/firefox-real.bin`;
  service = spawn(executable("dxo"), ["serve"], { env, stdio: "ignore", detached: process.platform !== "win32" });
  await until("isolated Dexo service", async () => {
    const token = (await readFile(path.join(state, "token"), "utf8")).trim();
    const response = await fetch("http://127.0.0.1:39009/v1/jobs", { headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500) });
    return response.ok;
  });
  console.log("[firefox-live] Isolated Dexo service responding");

  const port = await freePort();
  const base = `http://127.0.0.1:${port}`;
  driver = spawn(geckodriver, ["--host", "127.0.0.1", "--port", String(port), "--profile-root", profiles, "--allow-system-access", "--log", "debug"],
    { env, stdio: ["ignore", "ignore", "pipe"], detached: process.platform !== "win32" });
  driver.stderr.on("data", (chunk) => { driverLog = (driverLog + chunk.toString()).slice(-64000); });
  async function command(method, endpoint, payload, timeout = 15000) {
    const response = await fetch(base + endpoint, { method, headers: { "Content-Type": "application/json" },
      body: payload === undefined ? undefined : JSON.stringify(payload), signal: AbortSignal.timeout(timeout) });
    const result = await response.json();
    if (!response.ok || result.value?.error) throw new Error(`${method} ${endpoint}: ${JSON.stringify(result.value)}`);
    return result.value;
  }
  await until("geckodriver", async () => (await fetch(base + "/status", { signal: AbortSignal.timeout(500) })).ok);
  const session = await command("POST", "/session", { capabilities: { alwaysMatch: {
    browserName: "firefox", "moz:firefoxOptions": { binary: firefox, args: ["-headless"], prefs: {
      "browser.shell.checkDefaultBrowser": false, "datareporting.policy.dataSubmissionEnabled": false,
      "toolkit.telemetry.enabled": false,
    } },
  } } }, 90000);
  console.log(`[firefox-live] Firefox WebDriver session started (${session.capabilities.browserVersion})`);
  sessionID = session.sessionId;
  const prefix = `/session/${sessionID}`;
  if (captureStoreAsset) await command("POST", prefix + "/window/rect", { width: 1280, height: 800 });
  const addonID = await command("POST", prefix + "/moz/addon/install", { path: xpi, temporary: true });
  assert.equal(addonID, "bridge@getdexo.net");
  console.log("[firefox-live] Temporary extension installed");

  // Get this disposable profile's random moz-extension origin from Firefox.
  await command("POST", prefix + "/moz/context", { context: "chrome" });
  const uuidResult = await command("POST", prefix + "/execute/sync", {
    script: "return Services.prefs.getStringPref('extensions.webextensions.uuids');", args: [],
  });
  await command("POST", prefix + "/moz/context", { context: "content" });
  const uuid = JSON.parse(uuidResult)[addonID];
  assert.match(uuid, /^[0-9a-f-]{36}$/i);
  await command("POST", prefix + "/url", { url: `moz-extension://${uuid}/popup.html` });
  await until("Firefox extension popup", async () => (await command("POST", prefix + "/execute/sync", {
    script: "return document.readyState === 'complete' && !!document.querySelector('#link-form');", args: [],
  })) === true);
  if (testFirstRun) {
    await until("Firefox missing-host setup panel", async () => (await command("POST", prefix + "/execute/sync", {
      script: "const panel = document.querySelector('#connection-setup'); return panel && !panel.hidden && document.querySelector('#extension-id').textContent === 'bridge@getdexo.net' && document.querySelector('#connection-status').textContent.includes('native-host setup');",
      args: [],
    })) === true);
    run(executable("dexo-host-install"), ["-host", executable("dexo-native-host"), "-firefox"], env);
    hostRegistered = true;
    await command("POST", prefix + "/execute/sync", { script: "document.querySelector('#retry-connection').click();", args: [] });
    await until("Firefox native-host recovery", async () => (await command("POST", prefix + "/execute/sync", {
      script: "return document.querySelector('#connection-setup').hidden;", args: [],
    })) === true);
    console.log("Firefox showed missing-host setup and extension ID, then connected after native-host registration and retry.");
  }
  await command("POST", prefix + "/execute/sync", { script: "document.querySelector('#url').value = arguments[0]; document.querySelector('#link-form button[type=submit]').focus(); document.querySelector('#link-form').requestSubmit();", args: [url] });
  const message = await until("popup native handoff", async () => {
    const text = await command("POST", prefix + "/execute/sync", { script: "return document.querySelector('#message').textContent;", args: [] });
    return /^Queued file job [0-9a-f]{12}/.test(text) ? text : "";
  });
  const id = message.match(/[0-9a-f]{12}/)[0];
  console.log(`[firefox-live] Popup queued fixture job ${id}`);
  await until("popup submit focus restored", async () => (await command("POST", prefix + "/execute/sync", {
    script: "return document.activeElement === document.querySelector('#link-form button[type=submit]');", args: [],
  })) === true);
  await until("completed Dexo job", () => {
    const jobs = JSON.parse(run(executable("dxo"), ["ps", "-a", "-json"], env, 10000));
    const job = Array.isArray(jobs) ? jobs.find((item) => item.id === id) : null;
    return job?.state === "completed" && job;
  });
  const files = await readdir(path.join(home, "Downloads"));
  const downloaded = files.find((name) => name.startsWith("firefox-real-dexo-") && name.endsWith(".bin"));
  assert.ok(downloaded, `missing downloaded file in ${files.join(", ")}`);
  assert.deepEqual(await readFile(path.join(home, "Downloads", downloaded)), body);
  console.log("[firefox-live] Popup fixture completed with exact bytes");
  if (testDownloadHandoff) {
    const popupWindow = await command("GET", prefix + "/window");
    const toggle = await command("POST", prefix + "/element", { using: "css selector", value: "#auto-handoff" });
    await command("POST", prefix + `/element/${toggle["element-6066-11e4-a52e-4f735466cecf"]}/click`, {});
    await delay(1000);
    await command("POST", prefix + "/moz/context", { context: "chrome" });
    const permissionPrompt = await command("POST", prefix + "/execute/sync", {
      script: "const win = Services.wm.getMostRecentWindow('navigator:browser'); const panel = win?.PopupNotifications?.panel; const prompt = panel?.querySelector('#addon-webext-permissions-notification'); const primary = prompt?.querySelector('.popup-notification-primary-button') || prompt?.button; const info = {state:panel?.state, name:prompt?.getAttribute('name'), permission:prompt?.querySelector('#addon-webext-perm-list-required')?.textContent, primary:primary?.localName, candidates:[...(prompt?.querySelectorAll('*')||[])].filter(node=>node.localName.includes('button')).map(node=>({name:node.localName,classes:node.className}))}; if (panel?.state === 'open' && info.name === 'Dexo Download Manager' && info.permission?.includes('Download files') && primary) { primary.click(); info.accepted = true; } return info;",
      args: [],
    });
    assert.equal(permissionPrompt.accepted, true, `Firefox Downloads prompt missing Allow control: ${JSON.stringify(permissionPrompt)}`);
    await command("POST", prefix + "/moz/context", { context: "content" });
    await until("Firefox Downloads permission opt-in", async () => (await command("POST", prefix + "/execute/async", {
      script: "const done = arguments[arguments.length - 1]; browser.permissions.contains({permissions:['downloads']}).then(permission => browser.storage.local.get({autoHandoff:false}).then(state => done(permission && state.autoHandoff)));",
      args: [],
    })) === true, 20000);
    const browserWindow = await command("POST", prefix + "/window/new", { type: "tab" });
    await command("POST", prefix + "/window", { handle: browserWindow.handle });
    await command("POST", prefix + "/url", { url: `http://127.0.0.1:${fixture.address().port}/page` });
    const link = await command("POST", prefix + "/element", { using: "css selector", value: "#fixture" });
    await command("POST", prefix + `/element/${link["element-6066-11e4-a52e-4f735466cecf"]}/click`, {});
    await command("POST", prefix + "/window", { handle: popupWindow });
    const browserURL = `http://127.0.0.1:${fixture.address().port}/browser.bin`;
    const handoff = await until("Firefox browser-download handoff", async () => {
      const result = await command("POST", prefix + "/execute/async", {
        script: "const done = arguments[arguments.length - 1]; Promise.all([browser.storage.local.get({recentJobs:[]}), browser.downloads.search({})]).then(([state,downloads]) => done({recentJobs:state.recentJobs,downloads}));",
        args: [],
      });
      const job = result.recentJobs.find((entry) => entry.url === browserURL);
      const item = result.downloads.find((entry) => entry.url === browserURL);
      return job && item?.state === "interrupted" ? { job, item } : null;
    }, 30000);
    assert.equal(handoff.item.error, "USER_CANCELED");
    const completedJob = await until("completed browser-handoff Dexo job", () => {
      const jobs = JSON.parse(run(executable("dxo"), ["ps", "-a", "-json"], env, 10000));
      return jobs.find((item) => item.id === handoff.job.id && item.state === "completed");
    });
    assert.equal(path.dirname(completedJob.output), path.join(home, "Downloads"));
    assert.match(path.basename(completedJob.output), /^browser-dexo-[0-9a-f]{16}\.bin$/);
    assert.deepEqual(await readFile(completedJob.output), browserBody);
    console.log(`Firefox Downloads permission accepted; browser download ${handoff.item.id} canceled after Dexo queued ${handoff.job.id} and completed exact bytes.`);
  }
  if (captureStoreAsset) {
    await command("POST", prefix + "/execute/sync", {
      script: "document.querySelector('#refresh').click();", args: [],
    });
    await until("completed job in Firefox popup", async () => (await command("POST", prefix + "/execute/sync", {
      script: "return document.querySelector('#jobs').textContent;", args: [],
    })).includes("completed"));
    let png = Buffer.from(await command("GET", prefix + "/screenshot"), "base64");
    assert.equal(png.subarray(0, 8).toString("hex"), "89504e470d0a1a0a");
    const viewportWidth = png.readUInt32BE(16);
    const viewportHeight = png.readUInt32BE(20);
    if (viewportWidth !== 1280 || viewportHeight !== 800) {
      // WebDriver sets the outer window; its screenshot contains the smaller
      // content viewport. Adjust the outer dimensions by the observed delta.
      await command("POST", prefix + "/window/rect", {
        width: 1280 + (1280 - viewportWidth), height: 800 + (800 - viewportHeight),
      });
      png = Buffer.from(await command("GET", prefix + "/screenshot"), "base64");
    }
    assert.deepEqual([png.readUInt32BE(16), png.readUInt32BE(20)], [1280, 800], "Firefox store screenshot dimensions");
    const destination = path.join(repo, "store/assets/firefox-extension-popup-1280x800.png");
    await writeFile(destination, png);
    console.log(`Captured real Firefox popup at ${destination}`);
  }
  console.log(`Real Firefox ${session.capabilities.browserVersion}: popup → registered native host → shared Dexo queue → verified file (${id}); XPI SHA-256 ${xpiSHA256}`);
} catch (error) {
  console.error(`[firefox-live] Smoke failed before cleanup: ${error.message}`);
  error.message += driverLog ? `\nGeckodriver: ${driverLog.slice(-10000)}` : "";
  throw error;
} finally {
  console.log("[firefox-live] Cleaning up disposable browser, host, and files");
  if (sessionID && driver) {
    try { await fetch(`http://127.0.0.1:${driver.spawnargs[driver.spawnargs.indexOf("--port") + 1]}/session/${sessionID}`, { method: "DELETE", signal: AbortSignal.timeout(3000) }); } catch { /* Browser may have exited. */ }
  }
  for (const processHandle of [driver, service]) {
    if (!processHandle?.pid) continue;
    try {
      if (process.platform === "win32") {
        // geckodriver starts Firefox as a child. Killing only the driver
        // leaves Firefox holding the disposable profile open on Windows.
        const result = spawnSync("taskkill", ["/PID", String(processHandle.pid), "/T", "/F"],
          { stdio: "ignore", timeout: 15000 });
        if (result.error || result.status !== 0) processHandle.kill();
      } else process.kill(-processHandle.pid, "SIGTERM");
    } catch { /* Exited. */ }
  }
  if (fixture?.listening) await new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      fixture.closeAllConnections();
      fixture.unref();
      reject(new Error("Disposable HTTP fixture did not close within 5 seconds"));
    }, 5000);
    fixture.close((error) => {
      clearTimeout(timer);
      if (error) reject(error);
      else resolve();
    });
    fixture.closeAllConnections();
  });
  await delay(200);
  let uninstallError;
  if (hostRegistered) {
    try { run(executable("dexo-host-install"), ["-uninstall", "-firefox"], env); }
    catch (error) { uninstallError = error; }
  }
  // macOS can add inherited ACLs to disposable Downloads and Documents.
  if (process.platform === "darwin") spawnSync("chmod", ["-RN", home], { stdio: "ignore" });
  await rm(temp, { recursive: true, force: true, maxRetries: 10, retryDelay: 500 });
  if (uninstallError) throw uninstallError;
}
