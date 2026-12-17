// Opt-in browser smoke for the real Dexo queue UI. Requires Node 24+, Go,
// and CHROME_FOR_TESTING pointing at a Chrome for Testing executable.
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { createServer } from "node:http";
import { connect } from "node:net";
import { access, mkdtemp, mkdir, readFile, rm } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const binary = process.env.CHROME_FOR_TESTING;
if (!binary) throw new Error("Set CHROME_FOR_TESTING to a Chrome for Testing executable.");
await access(binary);
if (typeof WebSocket !== "function") throw new Error("Node 24+ with built-in WebSocket is required.");

const repository = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const temporary = await mkdtemp(path.join(os.tmpdir(), "dexo-ui-live-"));
const home = path.join(temporary, "home");
const profile = path.join(temporary, "chrome-profile");
const state = path.join(temporary, "state");
const output = path.join(temporary, "download.bin");
const dxo = path.join(temporary, process.platform === "win32" ? "dxo.exe" : "dxo");
const moduleCache = spawnSync("go", ["env", "GOMODCACHE"], { encoding: "utf8" }).stdout.trim();
const env = { ...process.env, HOME: home, XDG_CONFIG_HOME: path.join(home, ".config"),
  DEXO_HOME: state, GOCACHE: path.join(temporary, "go-cache"), GOMODCACHE: moduleCache };
if (process.platform === "darwin") env.CFFIXED_USER_HOME = home;
const origin = "http://127.0.0.1:39009";
const fixtureBytes = Buffer.alloc(2 * 1024 * 1024);
for (let index = 0; index < fixtureBytes.length; index++) fixtureBytes[index] = index % 251;
const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

async function until(label, read, timeout = 30000) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    try {
      const value = await read();
      if (value) return value;
    } catch { /* A child may still be starting or a fetch may be in flight. */ }
    await delay(100);
  }
  throw new Error(`Timed out waiting for ${label}`);
}

async function portFree() {
  await new Promise((resolve, reject) => {
    const socket = connect({ host: "127.0.0.1", port: 39009 });
    socket.setTimeout(500);
    socket.once("connect", () => { socket.destroy(); reject(new Error("Dexo port 39009 is occupied; refusing to use an existing service.")); });
    socket.once("error", (error) => { socket.destroy(); error.code === "ECONNREFUSED" ? resolve() : reject(error); });
    socket.once("timeout", () => { socket.destroy(); reject(new Error("Could not confirm Dexo port 39009 is free.")); });
  });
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
      const timer = setTimeout(() => { this.pending.delete(id); reject(new Error(`DevTools timeout: ${method}`)); }, 10000);
      this.pending.set(id, { resolve, reject, timer });
      this.socket.send(JSON.stringify({ id, method, params }));
    });
  }
  async evaluate(expression) {
    const value = await this.call("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true, userGesture: true });
    if (value.exceptionDetails) throw new Error(value.exceptionDetails.exception?.description || value.exceptionDetails.text);
    return value.result.value;
  }
  close() { this.socket.close(); }
}

let fixture;
let service;
let chrome;
let root;
let page;
let logs = "";
try {
  await portFree();
  await mkdir(home, { recursive: true });
  const build = spawnSync("go", ["build", "-o", dxo, "./cmd/dxo"], { cwd: repository, env, encoding: "utf8", timeout: 120000 });
  if (build.status !== 0) throw new Error(`Building disposable dxo failed: ${build.stderr || build.error}`);

  fixture = createServer((request, response) => {
    response.writeHead(200, { "Content-Type": "application/octet-stream", "Content-Length": fixtureBytes.length, "Cache-Control": "no-store" });
    if (request.method === "HEAD") { response.end(); return; }
    let offset = 0;
    const timer = setInterval(() => {
      if (response.destroyed) { clearInterval(timer); return; }
      const next = Math.min(offset + 32 * 1024, fixtureBytes.length);
      response.write(fixtureBytes.subarray(offset, next));
      offset = next;
      if (offset === fixtureBytes.length) { clearInterval(timer); response.end(); }
    }, 80);
    response.once("close", () => clearInterval(timer));
  });
  await new Promise((resolve) => fixture.listen(0, "127.0.0.1", resolve));
  const fixtureURL = `http://127.0.0.1:${fixture.address().port}/slow.bin`;

  service = spawn(dxo, ["serve"], { env, stdio: ["ignore", "ignore", "pipe"], detached: true });
  service.stderr.on("data", (data) => { logs = (logs + data).slice(-4000); });
  const token = await until("isolated Dexo service", async () => {
    const token = (await readFile(path.join(state, "token"), "utf8")).trim();
    const response = await fetch(`${origin}/v1/jobs`, { headers: { Authorization: `Bearer ${token}` }, signal: AbortSignal.timeout(500) });
    return response.ok ? token : null;
  });
  const bootstrap = await fetch(`${origin}/v1/ui/bootstrap`, { method: "POST", headers: { Authorization: `Bearer ${token}` } });
  assert.equal(bootstrap.status, 200);
  const { code } = await bootstrap.json();
  assert.match(code, /^[a-f0-9]{64}$/);

  // Hosted Ubuntu blocks unprivileged user namespaces for downloaded Chrome.
  // Permit the sandbox override only when the smoke explicitly opts in; this
  // browser sees only Dexo's disposable loopback service and fixture.
  const sandboxOverride = process.platform === "linux" && process.env.GITHUB_ACTIONS === "true" &&
    process.env.DEXO_CHROME_NO_SANDBOX === "1" ? ["--no-sandbox"] : [];
  chrome = spawn(binary, ["--headless=new", ...sandboxOverride, "--disable-gpu", "--disable-background-networking", "--no-proxy-server",
    "--use-mock-keychain", "--no-first-run", "--no-default-browser-check", `--user-data-dir=${profile}`,
    "--remote-debugging-port=0", "about:blank"], { env, stdio: ["ignore", "ignore", "pipe"], detached: true });
  chrome.stderr.on("data", (data) => { logs = (logs + data).slice(-4000); });
  chrome.on("error", (error) => { logs += `\n${error.message}`; });
  const port = await until("Chrome DevTools port", async () => Number((await readFile(path.join(profile, "DevToolsActivePort"), "utf8")).split("\n")[0]) || null);
  const endpoint = `http://127.0.0.1:${port}`;
  root = await DevTools.connect((await (await fetch(`${endpoint}/json/version`)).json()).webSocketDebuggerUrl);
  const url = `${origin}/ui/#code=${code}`;
  await root.call("Target.createTarget", { url });
  const target = await until("Dexo UI tab", async () => (await (await fetch(`${endpoint}/json/list`)).json()).find((entry) => entry.type === "page" && entry.url.startsWith(`${origin}/ui/`)));
  page = await DevTools.connect(target.webSocketDebuggerUrl);
  await until("authenticated Dexo UI", async () => page.evaluate(`document.querySelector("#auth-message")?.classList.contains("hidden") && sessionStorage.getItem("dexoToken") === ${JSON.stringify(token)} && !location.hash`));

  // A user may enter an invalid file-only value, then switch download type.
  // Hidden controls must leave native validation so the new form can submit.
  const typeValidation = await page.evaluate(`(() => {
    const form = document.querySelector("#add-form");
    const fields = form.elements;
    fields.url.value = "https://example.com/video";
    fields.output.value = "/tmp";
    fields.sha256.value = "invalid";
    fields.proxyUrl.value = "not a url";
    fields.parts.value = "0";
    fields.limitBps.value = "-1";
    const fileInvalid = !form.checkValidity();
    fields.type.value = "site";
    fields.type.dispatchEvent(new Event("change"));
    const siteValid = form.checkValidity();
    const hiddenDisabled = [fields.sha256, fields.proxyUrl, fields.parts, fields.limitBps].every(field => field.disabled);
    fields.type.value = "file";
    fields.type.dispatchEvent(new Event("change"));
    const fileInvalidAgain = !form.checkValidity();
    fields.url.value = "";
    fields.output.value = "";
    fields.sha256.value = "";
    fields.proxyUrl.value = "";
    fields.parts.value = "4";
    fields.limitBps.value = "0";
    return { fileInvalid, siteValid, hiddenDisabled, fileInvalidAgain };
  })()`);
  assert.deepEqual(typeValidation, { fileInvalid: true, siteValid: true, hiddenDisabled: true, fileInvalidAgain: true });

  // Exercise the rendered update control without depending on GitHub's live
  // availability. The service endpoint has its own authenticated Go tests.
  await page.evaluate(`(() => {
    const originalFetch = window.fetch.bind(window);
    window.__dexoUpdateRequests = 0;
    window.fetch = (input, options) => {
      if (new URL(input, location.href).pathname === "/v1/update/check") {
        window.__dexoUpdateRequests++;
        return Promise.resolve(new Response(JSON.stringify({
          status: "update_available", current_version: "v0.2.13",
          latest_version: "v0.2.14",
          release_url: "https://github.com/GetDexo/dexo/releases/tag/v0.2.14"
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return originalFetch(input, options);
    };
  })()`);
  assert.equal(await page.evaluate("window.__dexoUpdateRequests"), 0, "UI checked for updates before the user asked");
  await page.evaluate(`(() => { const button = document.querySelector("#check-update"); button.focus(); button.click(); })()`);
  await until("update result in rendered UI", async () => page.evaluate(`
    window.__dexoUpdateRequests === 1 &&
    document.querySelector("#update-message").textContent.includes("v0.2.14 is available") &&
    document.querySelector("#update-release").href === "https://github.com/GetDexo/dexo/releases/tag/v0.2.14" &&
    !document.querySelector("#update-release").classList.contains("hidden") &&
    document.activeElement?.id === "check-update"`));

  const dropped = await page.evaluate(`(() => {
    const card = document.querySelector(".add-card");
    const form = document.querySelector("#add-form");
    const batch = document.querySelector("#batch-form");
    function drop(text) {
      const dataTransfer = new DataTransfer();
      dataTransfer.setData("text/uri-list", text);
      const event = new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer });
      card.dispatchEvent(event);
      return event.defaultPrevented;
    }
    const singlePrevented = drop(${JSON.stringify(fixtureURL)});
    const single = { type: form.elements.type.value, url: form.elements.url.value,
      focus: document.activeElement?.id, message: document.querySelector("#form-message").textContent };
    const magnetPrevented = drop("magnet:?xt=urn:btih:abc");
    const magnet = { type: form.elements.type.value, url: form.elements.url.value, focus: document.activeElement?.id };
    drop("https://example.com/after-magnet.zip");
    const afterMagnet = { type: form.elements.type.value, url: form.elements.url.value };
    const batchPrevented = drop("https://example.com/one\\r\\nhttps://example.com/two");
    const multi = { urls: batch.elements.urls.value, focus: document.activeElement?.id,
      message: document.querySelector("#batch-message").textContent };
    drop("javascript:alert(1)");
    const rejected = { url: form.elements.url.value, urls: batch.elements.urls.value,
      error: document.querySelector("#form-message").classList.contains("error") };
    batch.elements.urls.value = "";
    form.elements.url.value = "";
    form.elements.type.value = "file";
    form.elements.type.dispatchEvent(new Event("change", { bubbles: true }));
    return { singlePrevented, magnetPrevented, batchPrevented, single, magnet, afterMagnet, multi, rejected };
  })()`);
  assert.deepEqual(dropped, {
    singlePrevented: true, magnetPrevented: true, batchPrevented: true,
    single: { type: "file", url: fixtureURL, focus: "url", message: "Link added to the form. Review the download type and destination before adding." },
    magnet: { type: "torrent", url: "magnet:?xt=urn:btih:abc", focus: "url" },
    afterMagnet: { type: "file", url: "https://example.com/after-magnet.zip" },
    multi: { urls: "https://example.com/one\nhttps://example.com/two", focus: "batch-urls",
      message: "Added 2 links to the batch form. Review them and choose an output folder before adding." },
    rejected: { url: "https://example.com/after-magnet.zip", urls: "https://example.com/one\nhttps://example.com/two", error: true },
  }, "link drop did not populate and focus the intended form without submitting");
  const afterDrop = await fetch(`${origin}/v1/jobs`, { headers: { Authorization: `Bearer ${token}` } });
  assert.deepEqual(await afterDrop.json(), [], "dragging a link submitted a job without confirmation");

  const outputRequired = await page.evaluate(`(() => {
    const form = document.querySelector("#add-form");
    const values = { file: form.elements.output.required };
    for (const type of ["site", "ftp", "file"]) {
      form.elements.type.value = type;
      form.elements.type.dispatchEvent(new Event("change", { bubbles: true }));
      values[type] = form.elements.output.required;
    }
    return values;
  })()`);
  assert.deepEqual(outputRequired, { file: false, site: true, ftp: true }, "file output should be optional while site/FTP destinations remain required");

  await page.evaluate(`(() => {
    const form = document.querySelector("#add-form");
    form.elements.url.value = ${JSON.stringify(fixtureURL)};
    form.elements.output.value = ${JSON.stringify(output)};
    form.elements.parts.value = "1";
    document.querySelector("#add-button").focus();
    form.requestSubmit();
  })()`);
  const id = await until("job added through UI", async () => {
    const message = await page.evaluate("document.querySelector('#form-message').textContent");
    return /^Added [a-f0-9]{12}$/.test(message) ? message.slice(6) : null;
  });
  await until("Add button focus restored", async () => page.evaluate('document.activeElement?.id === "add-button"'));
  await page.evaluate(`(() => {
    const form = document.querySelector("#settings-form");
    form.querySelector("button").focus();
    form.requestSubmit();
  })()`);
  await until("Save limits button focus restored", async () => page.evaluate(`
    document.querySelector("#settings-message").textContent === "Queue limits saved." &&
    document.activeElement === document.querySelector("#settings-form button")`));
  const readJob = async () => {
    const response = await fetch(`${origin}/v1/jobs/${id}`, { headers: { Authorization: `Bearer ${token}` } });
    assert.equal(response.status, 200);
    return response.json();
  };
  await until("in-flight transfer", async () => { const job = await readJob(); return job.state === "running" && job.bytes_done > 0; });
  await until("Pause button in rendered UI", async () => page.evaluate(`Boolean(document.querySelector('[data-job-id="${id}"] [data-job-action="pause"]'))`));
  await page.evaluate(`(() => {
    const card = document.querySelector('[data-job-id="${id}"]');
    window.__dexoFocusedPause = card.querySelector('[data-job-action="pause"]');
    window.__dexoProgressBefore = card.querySelector('.progress-bar')?.value || 0;
    window.__dexoPauseFocusEvents = 0;
    window.__dexoFocusedPause.addEventListener('focus', () => window.__dexoPauseFocusEvents++);
    window.__dexoFocusedPause.focus();
  })()`);
  const progressBefore = (await readJob()).bytes_done;
  await until("transfer progress after focusing Pause", async () => {
    const job = await readJob();
    return job.state === "running" && job.bytes_done > progressBefore;
  });
  await page.evaluate("refresh()");
  assert.equal(await page.evaluate(`(() => {
    const card = document.querySelector('[data-job-id="${id}"]');
    const button = card?.querySelector('[data-job-action="pause"]');
    return button === window.__dexoFocusedPause && document.activeElement === button &&
      window.__dexoPauseFocusEvents === 1 && card.querySelector('.progress-bar').value > window.__dexoProgressBefore;
  })()`), true, "progress refresh replaced the focused Pause control");
  await page.evaluate(`document.querySelector('[data-job-id="${id}"] [data-job-action="pause"]').click()`);
  await until("paused job in service and UI", async () => {
    const job = await readJob();
    const badge = await page.evaluate(`document.querySelector('[data-job-id="${id}"] .badge')?.textContent`);
    return job.state === "paused" && badge === "paused";
  });
  await until("Resume button in rendered UI", async () => page.evaluate(`Boolean(document.querySelector('[data-job-id="${id}"] [data-job-action="resume"]'))`));
  // Simulate a state change made by another client while Resume has keyboard
  // focus. The focused button disappears; the next action in that job should
  // receive focus instead of sending the user back to the whole queue.
  const remoteFocus = await page.evaluate(`(async () => {
    const resume = document.querySelector('[data-job-id="${id}"] [data-job-action="resume"]');
    resume.focus();
    const originalFetch = window.fetch;
    window.fetch = async (input, options) => {
      const response = await originalFetch(input, options);
      if (new URL(input, location.href).pathname !== "/v1/jobs") return response;
      const jobs = await response.json();
      const changed = jobs.map(job => job.id === "${id}" ? { ...job, state: "canceled" } : job);
      return new Response(JSON.stringify(changed), { status: 200, headers: { "Content-Type": "application/json" } });
    };
    try {
      await refresh();
      return { ok: document.activeElement === document.querySelector('[data-job-id="${id}"] [data-job-action="rm"]'),
        active: document.activeElement?.outerHTML, badge: document.querySelector('[data-job-id="${id}"] .badge')?.textContent };
    } finally { window.fetch = originalFetch; }
  })()`);
  assert.equal(remoteFocus.ok, true, `remote job state change lost keyboard focus: ${JSON.stringify(remoteFocus)}`);
  await page.evaluate("refresh()");
  await until("focus returns to current job action", async () => page.evaluate(`document.activeElement === document.querySelector('[data-job-id="${id}"] [data-job-action="resume"]')`));
  await page.evaluate(`document.querySelector('[data-job-id="${id}"] [data-job-action="resume"]').click()`);
  await until("completed job in service and UI", async () => {
    const job = await readJob();
    const badge = await page.evaluate(`document.querySelector('[data-job-id="${id}"] .badge')?.textContent`);
    return job.state === "completed" && badge === "completed";
  }, 45000);
  const downloaded = await readFile(output);
  assert.deepEqual(downloaded, fixtureBytes);
  await page.evaluate(`(() => {
    const originalFetch = window.fetch;
    window.__dexoInstallRequests = 0;
    window.__dexoInstallRequest = null;
    window.fetch = (input, options) => {
      if (new URL(input, location.href).pathname === "/v1/update/install") {
        window.__dexoInstallRequests++;
        window.__dexoInstallRequest = { method: options?.method, body: JSON.parse(options?.body || "null") };
        return Promise.resolve(new Response(JSON.stringify({
          version: "v0.2.14", result_path: "/disposable/update-result.txt"
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return originalFetch(input, options);
    };
    window.confirm = () => false;
    document.querySelector("#install-update").click();
  })()`);
  assert.equal(await page.evaluate("window.__dexoInstallRequests"), 0, "UI installed an update after confirmation was declined");
  await page.evaluate(`(() => {
    window.confirm = (message) => { window.__dexoInstallConfirmation = message; return true; };
    document.querySelector("#install-update").click();
  })()`);
  await until("confirmed update handoff in rendered UI", async () => page.evaluate(`
    window.__dexoInstallRequests === 1 &&
    window.__dexoInstallRequest.method === "POST" &&
    window.__dexoInstallRequest.body.version === "v0.2.14" &&
    window.__dexoInstallConfirmation.includes("active downloads") &&
    document.querySelector("#update-message").textContent.includes("/disposable/update-result.txt") &&
    document.activeElement?.id === "update-message"`));
  await page.evaluate(`(() => {
    const previousFetch = window.fetch;
    const now = new Date().toISOString();
    const jobs = Array.from({ length: 2500 }, (_, index) => ({
      id: 'bulk-' + index, type: 'file', url: 'https://example.com/file-' + index,
      output: '/tmp/file-' + index, parts: 1, category: index % 2 ? 'Bulk A' : 'Bulk B',
      state: 'completed', bytes_done: 0, created_at: new Date(Date.now() + index).toISOString(), updated_at: now,
    }));
    window.fetch = (input, options) => new URL(input, location.href).pathname === '/v1/jobs'
      ? Promise.resolve(new Response(JSON.stringify(jobs), { status: 200, headers: { 'Content-Type': 'application/json' } }))
      : previousFetch(input, options);
    window.__dexoRestoreQueueFetch = () => { window.fetch = previousFetch; };
  })()`);
  await page.evaluate("refresh()");
  assert.deepEqual(await page.evaluate(`({
    cards: document.querySelectorAll('#jobs [data-job-id]').length,
    newest: document.querySelector('#jobs [data-job-id]')?.dataset.jobId,
    count: document.querySelector('#queue-count').textContent,
    older: !document.querySelector('#queue-older').classList.contains('hidden'),
    newer: !document.querySelector('#queue-newer').classList.contains('hidden'),
  })`), { cards: 100, newest: 'bulk-2499', count: '100 of 2500 jobs shown, page 1 of 25, newest first', older: true, newer: false },
  'large queue rendered more than one page or hid the newest job');
  await page.evaluate("document.querySelector('#queue-older').click()");
  await until("second large-queue page", async () => page.evaluate(`
    document.querySelectorAll('#jobs [data-job-id]').length === 100 &&
    document.querySelector('#jobs [data-job-id]')?.dataset.jobId === 'bulk-2399' &&
    document.querySelector('#queue-count').textContent === '100 of 2500 jobs shown, page 2 of 25, newest first' &&
    document.activeElement?.id === 'jobs' &&
    document.querySelector('#jobs').getAttribute('aria-describedby') === 'queue-count'`));
  await page.evaluate("document.querySelector('#queue-newer').click()");
  await until("newer large-queue page", async () => page.evaluate(`
    document.querySelectorAll('#jobs [data-job-id]').length === 100 &&
    document.querySelector('#jobs [data-job-id]')?.dataset.jobId === 'bulk-2499' &&
    document.activeElement?.id === 'jobs'`));
  for (let pageNumber = 2; pageNumber <= 25; pageNumber++) {
    await page.evaluate("document.querySelector('#queue-older').click()");
    await until(`large-queue page ${pageNumber}`, async () => page.evaluate(`
      document.querySelectorAll('#jobs [data-job-id]').length === 100 &&
      document.querySelector('#queue-count').textContent.includes('page ${pageNumber} of 25')`));
  }
  assert.deepEqual(await page.evaluate(`({
    oldest: document.querySelector('#jobs [data-job-id]')?.dataset.jobId,
    olderHidden: document.querySelector('#queue-older').classList.contains('hidden'),
    newerVisible: !document.querySelector('#queue-newer').classList.contains('hidden'),
  })`), { oldest: 'bulk-99', olderHidden: true, newerVisible: true },
  'paging through all 2,500 jobs lost the oldest page or grew the DOM');
  await page.evaluate(`(() => {
    const filter = document.querySelector('#category-filter');
    filter.value = 'category:Bulk A';
    filter.dispatchEvent(new Event('change'));
  })()`);
  await until("large-queue category resets the visible page", async () => page.evaluate(`
    document.querySelectorAll('#jobs [data-job-id]').length === 100 &&
    document.querySelector('#queue-count').textContent === '100 of 1250 matching jobs shown, page 1 of 13, newest first' &&
    document.querySelector('#jobs [data-job-id]')?.dataset.jobId === 'bulk-2499'`));
  await page.evaluate(`(() => {
    const search = document.querySelector('#queue-search');
    search.focus();
    search.value = 'FILE-1733';
    search.dispatchEvent(new Event('input'));
  })()`);
  await until("search finds an older job across all pages", async () => page.evaluate(`
    document.querySelectorAll('#jobs [data-job-id]').length === 1 &&
    document.querySelector('#jobs [data-job-id]')?.dataset.jobId === 'bulk-1733' &&
    document.querySelector('#queue-count').textContent === '1 matching job shown, newest first' &&
    document.activeElement?.id === 'queue-search'`));
  await page.evaluate(`(() => {
    const search = document.querySelector('#queue-search');
    search.value = 'no-such-download';
    search.dispatchEvent(new Event('input'));
  })()`);
  await until("search gives a useful empty result", async () => page.evaluate(`
    document.querySelectorAll('#jobs [data-job-id]').length === 0 &&
    document.querySelector('#queue-count').textContent === '0 matching jobs shown' &&
    document.querySelector('#jobs .empty')?.textContent === 'No downloads match these filters.'`));
  await page.evaluate(`(() => {
    window.__dexoRestoreQueueFetch();
    const filter = document.querySelector('#category-filter');
    filter.value = '';
    filter.dispatchEvent(new Event('change'));
    const search = document.querySelector('#queue-search');
    search.value = '';
    search.dispatchEvent(new Event('input'));
  })()`);
  await until("real queue restored after large-queue check", async () => page.evaluate(`
    document.querySelectorAll('#jobs [data-job-id]').length === 1 &&
    document.querySelector('#jobs [data-job-id]')?.dataset.jobId === '${id}'`));
  console.log(`Chrome UI added, paused, resumed, and completed ${id} (${downloaded.length} exact bytes) through isolated Dexo service`);
} catch (error) {
  console.error(`Dexo UI live smoke failed: ${error.stack || error}\n${logs}`);
  process.exitCode = 1;
} finally {
  page?.close();
  root?.close();
  if (service) spawnSync(dxo, ["shutdown"], { env, encoding: "utf8", timeout: 10000 });
  for (const child of [chrome, service]) {
    if (!child?.pid) continue;
    try {
      if (process.platform === "win32") child.kill("SIGTERM");
      else process.kill(-child.pid, "SIGTERM");
    } catch { /* Already exited. */ }
  }
  await delay(300);
  for (const child of [chrome, service]) {
    if (!child?.pid || process.platform === "win32") continue;
    try { process.kill(-child.pid, "SIGKILL"); } catch { /* Already exited. */ }
  }
  fixture?.closeAllConnections();
  if (fixture) await new Promise((resolve) => fixture.close(resolve));
  await rm(temporary, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
}
