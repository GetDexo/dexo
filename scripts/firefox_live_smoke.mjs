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
if (process.argv.some((argument) => argument.startsWith("--") && argument !== "--capture-store-asset")) {
  throw new Error("Only --capture-store-asset is supported.");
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
  run(executable("dexo-host-install"), ["-host", executable("dexo-native-host"), "-firefox"], env);
  hostRegistered = true;
  if (!extensionArchive) run("python3", ["scripts/package_extensions.py", "--output", temp], env);
  const xpi = extensionArchive || path.join(temp, "dexo-firefox.xpi");
  const xpiSHA256 = createHash("sha256").update(await readFile(xpi)).digest("hex");
  const body = Buffer.from("Dexo real Firefox native handoff\n");
  fixture = createServer((_request, response) => {
    response.writeHead(200, { "Content-Type": "application/octet-stream", "Content-Length": body.length });
    response.end(body);
  });
  await new Promise((resolve) => fixture.listen(0, "127.0.0.1", resolve));
  const url = `http://127.0.0.1:${fixture.address().port}/firefox-real.bin`;
  service = spawn(executable("dxo"), ["serve"], { env, stdio: "ignore", detached: process.platform !== "win32" });
  await until("isolated Dexo service", async () => {
    const token = (await readFile(path.join(state, "token"), "utf8")).trim();
    const response = await fetch("http://127.0.0.1:39009/v1/jobs", { headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500) });
    return response.ok;
  });

  const port = await freePort();
  const base = `http://127.0.0.1:${port}`;
  driver = spawn(geckodriver, ["--host", "127.0.0.1", "--port", String(port), "--profile-root", profiles, "--allow-system-access", "--log", "debug"],
    { env, stdio: ["ignore", "ignore", "pipe"], detached: process.platform !== "win32" });
  driver.stderr.on("data", (chunk) => { driverLog += chunk.toString(); });
  async function command(method, endpoint, payload) {
    const response = await fetch(base + endpoint, { method, headers: { "Content-Type": "application/json" },
      body: payload === undefined ? undefined : JSON.stringify(payload), signal: AbortSignal.timeout(15000) });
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
  } } });
  sessionID = session.sessionId;
  const prefix = `/session/${sessionID}`;
  if (captureStoreAsset) await command("POST", prefix + "/window/rect", { width: 1280, height: 800 });
  const addonID = await command("POST", prefix + "/moz/addon/install", { path: xpi, temporary: true });
  assert.equal(addonID, "bridge@getdexo.net");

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
  await command("POST", prefix + "/execute/sync", { script: "document.querySelector('#url').value = arguments[0]; document.querySelector('#link-form button[type=submit]').focus(); document.querySelector('#link-form').requestSubmit();", args: [url] });
  const message = await until("popup native handoff", async () => {
    const text = await command("POST", prefix + "/execute/sync", { script: "return document.querySelector('#message').textContent;", args: [] });
    return /^Queued file job [0-9a-f]{12}/.test(text) ? text : "";
  });
  const id = message.match(/[0-9a-f]{12}/)[0];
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
  error.message += driverLog ? `\nGeckodriver: ${driverLog.slice(-10000)}` : "";
  throw error;
} finally {
  if (sessionID && driver) {
    try { await fetch(`http://127.0.0.1:${driver.spawnargs[driver.spawnargs.indexOf("--port") + 1]}/session/${sessionID}`, { method: "DELETE", signal: AbortSignal.timeout(3000) }); } catch { /* Browser may have exited. */ }
  }
  for (const processHandle of [driver, service]) {
    if (!processHandle?.pid) continue;
    try { process.platform === "win32" ? processHandle.kill() : process.kill(-processHandle.pid, "SIGTERM"); } catch { /* Exited. */ }
  }
  if (fixture) await new Promise((resolve) => fixture.close(resolve));
  await delay(200);
  let uninstallError;
  if (hostRegistered) {
    try { run(executable("dexo-host-install"), ["-uninstall", "-firefox"], env); }
    catch (error) { uninstallError = error; }
  }
  // macOS marks a newly created ~/Downloads with an ACL that denies deletion.
  // This is the disposable home, so clear that ACL before removing the fixture.
  if (process.platform === "darwin") spawnSync("chmod", ["-N", path.join(home, "Downloads")], { stdio: "ignore" });
  await rm(temp, { recursive: true, force: true, maxRetries: 10, retryDelay: 500 });
  if (uninstallError) throw uninstallError;
}
