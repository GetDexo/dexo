const HOST = "net.getdexo.bridge";
const api = globalThis.browser || chrome;
const isFirefox = Boolean(globalThis.browser);
const message = document.querySelector("#message");
const jobs = document.querySelector("#jobs");
const recentStatus = document.querySelector("#recent-status");
const pageButton = document.querySelector("#page");
const linkForm = document.querySelector("#link-form");
const urlInput = document.querySelector("#url");
const collectButton = document.querySelector("#collect-links");
const linksPanel = document.querySelector("#links-panel");
const linksCount = document.querySelector("#links-count");
const collectedList = document.querySelector("#collected-links");
const addSelectedButton = document.querySelector("#add-selected-links");
const linksStatus = document.querySelector("#links-status");
let collectedLinks = [];
let collectedTab = null;
const handoffToggle = document.querySelector("#auto-handoff");
const handoffMessage = document.querySelector("#handoff-message");
const connectionSetup = document.querySelector("#connection-setup");
const connectionStatus = document.querySelector("#connection-status");
const retryConnection = document.querySelector("#retry-connection");
document.querySelector("#extension-id").textContent = api.runtime.id || globalThis.chrome?.runtime?.id || "Unavailable";

function showConnectionSetup() {
  connectionSetup.hidden = false;
  connectionStatus.textContent = "The browser cannot reach Dexo's local bridge. Check the native-host setup, then retry.";
}

function hideConnectionSetup() {
  connectionSetup.hidden = true;
  connectionStatus.textContent = "";
}

async function native(request) {
  try {
    const reply = isFirefox ? await api.runtime.sendNativeMessage(HOST, request) : await new Promise((resolve, reject) => api.runtime.sendNativeMessage(HOST, request, (response) => {
      const error = api.runtime.lastError;
      if (error) reject(new Error(error.message));
      else resolve(response);
    }));
    if (request.type === "ping" && !reply?.ok) throw new Error("Dexo's native host did not answer.");
    hideConnectionSetup();
    return reply;
  } catch (error) {
    showConnectionSetup();
    throw error;
  }
}

async function checkConnection() {
  const restoreFocus = document.activeElement === retryConnection;
  retryConnection.disabled = true;
  try { await native({ type: "ping" }); }
  catch { /* The setup panel gives recovery steps. */ }
  finally {
    retryConnection.disabled = false;
    if (restoreFocus && document.activeElement === document.body) (connectionSetup.hidden ? pageButton : retryConnection).focus();
  }
}

function storageGet() {
  if (isFirefox) return api.storage.local.get({ recentJobs: [], autoHandoff: false });
  return new Promise((resolve) => api.storage.local.get({ recentJobs: [], autoHandoff: false }, resolve));
}

function storageSet(value) {
  if (isFirefox) return api.storage.local.set(value);
  return new Promise((resolve, reject) => api.storage.local.set(value, () => {
    const error = api.runtime.lastError;
    if (error) reject(new Error(error.message));
    else resolve();
  }));
}

function activeTab() {
  if (isFirefox) return api.tabs.query({ active: true, currentWindow: true }).then((tabs) => tabs[0]);
  return new Promise((resolve) => api.tabs.query({ active: true, currentWindow: true }, (tabs) => resolve(tabs[0])));
}

// This function is copied into the current page only after the user clicks
// Collect page links. It cannot read popup state or call the native bridge.
function collectPageLinks() {
  const found = [];
  const seen = new Set();
  for (const anchor of document.querySelectorAll("a[href]")) {
    try {
      const raw = anchor.getAttribute("href");
      const url = new URL(raw, document.baseURI);
      if (!["http:", "https:", "ftp:", "ftps:", "ftpes:"].includes(url.protocol)) continue;
      const authority = raw.match(/^(?:[a-z][a-z0-9+.-]*:)?\/\/([^/?#]*)/i)?.[1] || "";
      if (url.username || url.password || authority.includes("@")) continue;
      if (["ftp:", "ftps:", "ftpes:"].includes(url.protocol) && url.search) continue;
      url.hash = "";
      if (seen.has(url.href)) continue;
      seen.add(url.href);
      const label = (anchor.textContent || anchor.getAttribute("aria-label") || anchor.getAttribute("download") || "").trim().slice(0, 100);
      found.push({ url: url.href, label });
      if (found.length === 200) break;
    } catch { /* Skip malformed links. */ }
  }
  return found;
}

function executeLinkCollector(tabId) {
  const request = { target: { tabId }, func: collectPageLinks };
  if (isFirefox) return api.scripting.executeScript(request);
  return new Promise((resolve, reject) => api.scripting.executeScript(request, (results) => {
    const error = api.runtime.lastError;
    if (error) reject(new Error(error.message));
    else resolve(results);
  }));
}

function renderCollectedLinks() {
  collectedList.replaceChildren();
  for (const [index, entry] of collectedLinks.entries()) {
    const row = document.createElement("li");
    const label = document.createElement("label");
    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    checkbox.checked = Boolean(entry.selected);
    checkbox.addEventListener("change", () => {
      entry.selected = checkbox.checked;
      addSelectedButton.disabled = !collectedLinks.some((link) => link.selected);
    });
    const details = document.createElement("span");
    details.textContent = entry.label || entry.url;
    const url = document.createElement("small");
    url.textContent = entry.url;
    details.append(url);
    label.append(checkbox, details);
    row.append(label);
    collectedList.append(row);
  }
  linksPanel.hidden = !collectedLinks.length;
  linksCount.textContent = `${collectedLinks.length} distinct link${collectedLinks.length === 1 ? "" : "s"} found. Select up to 50 at a time.`;
  addSelectedButton.disabled = !collectedLinks.some((link) => link.selected);
}

async function collectLinks() {
  collectButton.disabled = true;
  linksStatus.textContent = "Inspecting links on this page…";
  linksStatus.classList.remove("error");
  try {
    const tab = await activeTab();
    if (!Number.isInteger(tab?.id)) throw new Error("No web page is available in this tab.");
    const results = await executeLinkCollector(tab.id);
    const list = results?.[0]?.result;
    if (!Array.isArray(list)) throw new Error("The browser could not inspect this page.");
    collectedTab = { id: tab.id, url: tab.url };
    collectedLinks = list.filter((entry) => entry && typeof entry.url === "string" && validURL(entry.url, "enqueue")).slice(0, 200);
    renderCollectedLinks();
    linksStatus.textContent = collectedLinks.length ? "Choose links to add to Dexo." : "No downloadable HTTP or FTP links were found on this page.";
  } catch (error) {
    collectedTab = null;
    collectedLinks = [];
    renderCollectedLinks();
    linksStatus.textContent = `Could not inspect this page: ${error.message}`;
    linksStatus.classList.add("error");
  } finally { collectButton.disabled = false; }
}

async function addSelectedLinks() {
  const selected = collectedLinks.filter((link) => link.selected);
  if (!selected.length) return;
  if (selected.length > 50) {
    linksStatus.textContent = "Choose at most 50 links at a time.";
    linksStatus.classList.add("error");
    return;
  }
  try {
    const tab = await activeTab();
    if (!collectedTab || tab?.id !== collectedTab.id || tab.url !== collectedTab.url) {
      collectedTab = null;
      collectedLinks = [];
      renderCollectedLinks();
      linksStatus.textContent = "Page changed. Collect links again.";
      linksStatus.classList.add("error");
      return;
    }
  } catch {
    linksStatus.textContent = "Could not check this page. Collect links again.";
    linksStatus.classList.add("error");
    return;
  }
  addSelectedButton.disabled = true;
  collectButton.disabled = true;
  linksStatus.classList.remove("error");
  linksStatus.textContent = `Queueing ${selected.length} selected link${selected.length === 1 ? "" : "s"}…`;
  let queued = 0;
  let failed = 0;
  for (const link of selected) {
    if (!validURL(link.url, "enqueue")) { failed++; continue; }
    let reply;
    try {
      reply = await native({ type: "enqueue", url: link.url });
    } catch (error) {
      failed += selected.length - queued - failed;
      showConnectionSetup();
      break;
    }
    if (!confirmedQueueReply(reply)) { failed++; continue; }
    link.selected = false;
    queued++;
    linksStatus.textContent = `Queued ${queued} of ${selected.length} selected links…`;
    try {
      const { recentJobs = [] } = await storageGet();
      await storageSet({ recentJobs: [{ id: reply.job_id, kind: "File", url: link.url, state: reply.state || "queued" }, ...recentJobs.filter((entry) => entry.id !== reply.job_id)].slice(0, 10) });
    } catch { /* Native confirmation is authoritative; recent history is best effort. */ }
  }
  renderCollectedLinks();
  linksStatus.textContent = `Queued ${queued} link${queued === 1 ? "" : "s"}${failed ? `; ${failed} not queued. Keep those selected and retry.` : "."}`;
  linksStatus.classList.toggle("error", Boolean(failed));
  try { if (queued) await refresh(); }
  catch { /* The submissions are saved even if status refresh fails. */ }
  collectButton.disabled = false;
}

function permissionRequest() {
  const permissions = { permissions: ["downloads"] };
  if (isFirefox) return api.permissions.request(permissions);
  return new Promise((resolve, reject) => api.permissions.request(permissions, (granted) => {
    const error = api.runtime.lastError;
    if (error) reject(new Error(error.message));
    else resolve(granted);
  }));
}

function permissionContains() {
  const permissions = { permissions: ["downloads"] };
  if (isFirefox) return api.permissions.contains(permissions);
  return new Promise((resolve) => api.permissions.contains(permissions, resolve));
}

function permissionRemove() {
  const permissions = { permissions: ["downloads"] };
  if (isFirefox) return api.permissions.remove(permissions);
  return new Promise((resolve) => api.permissions.remove(permissions, resolve));
}

function notice(text, error = false) {
  message.textContent = text;
  message.classList.toggle("error", error);
}

function confirmedQueueReply(reply) {
  return reply?.ok === true && /^[0-9a-f]{12}$/.test(reply.job_id || "")
    && ["queued", "running"].includes(reply.state);
}

function validURL(value, type) {
  try {
    const parsed = new URL(value);
    // URL.username is empty for `https://@host/`, but the service still
    // rejects that explicit user-info marker. Check the raw authority too.
    const authority = value.match(/^[a-z][a-z0-9+.-]*:\/\/([^/?#]*)/i)?.[1] || "";
    const hasUserInfo = authority.includes("@");
    return type === "enqueue_torrent" ? parsed.protocol === "magnet:" && parsed.searchParams.has("xt")
      : type === "enqueue_site" ? ["http:", "https:"].includes(parsed.protocol)
          && Boolean(parsed.hostname) && !hasUserInfo && !/[ \t\r\n]/.test(value)
        : ["http:", "https:", "ftp:", "ftps:", "ftpes:"].includes(parsed.protocol)
          && Boolean(parsed.hostname) && !hasUserInfo && !parsed.hash
          && (!["ftp:", "ftps:", "ftpes:"].includes(parsed.protocol) || !parsed.search);
  } catch { return false; }
}

function render(list) {
  jobs.replaceChildren();
  if (!list.length) {
    const empty = document.createElement("li");
    empty.textContent = "No jobs submitted from this browser yet.";
    jobs.append(empty);
    return;
  }
  for (const job of list) {
    const row = document.createElement("li");
    const title = document.createElement("strong");
    title.textContent = `${job.kind}: ${job.state || "unknown"}`;
    const detail = document.createElement("span");
    detail.textContent = `${job.id} · ${job.url}`;
    detail.title = job.url;
    row.append(title, detail);
    jobs.append(row);
  }
}

async function refresh() {
  const { recentJobs = [] } = await storageGet();
  let failures = 0;
  const updated = await Promise.all(recentJobs.map(async (job) => {
    try {
      const reply = await native({ type: "status", id: job.id });
      if (reply?.ok && reply.job_id === job.id && ["queued", "running", "paused", "completed", "failed", "canceled"].includes(reply.state)) {
        return { ...job, state: reply.state };
      }
    } catch { /* Keep the last known state when Dexo is unavailable. */ }
    failures++;
    return job;
  }));
  const latest = (await storageGet()).recentJobs || [];
  const states = new Map(updated.map((job) => [job.id, job.state]));
  const merged = latest.map((job) => ({ ...job, state: states.get(job.id) || job.state }));
  await storageSet({ recentJobs: merged });
  render(merged);
  recentStatus.textContent = failures
    ? `Could not update ${failures} of ${merged.length} recent job statuses. Check the Dexo connection.`
    : merged.length ? `Checked ${merged.length} recent job status${merged.length === 1 ? "" : "es"}.` : "No recent submissions.";
}

async function submit(url, type, button) {
  if (type === "enqueue" && /^magnet:\?/i.test(url)) type = "enqueue_torrent";
  if (!validURL(url, type)) {
    notice(type === "enqueue_site" ? "Enter an HTTP or HTTPS page URL without embedded credentials." : "Enter an HTTP, HTTPS, FTP, FTPS, FTPES, or magnet URL without embedded credentials. FTP links cannot include a query or fragment.", true);
    if (type !== "enqueue_site") {
      urlInput.setAttribute("aria-invalid", "true");
      urlInput.focus();
    }
    return;
  }
  if (type !== "enqueue_site") urlInput.removeAttribute("aria-invalid");
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  notice("Sending to Dexo…");
  try {
    const reply = await native({ type, url });
    if (!confirmedQueueReply(reply)) throw new Error(reply?.error || "Dexo did not confirm a queued job.");
    const kind = type === "enqueue_site" ? "Site media" : type === "enqueue_torrent" ? "Torrent" : "File";
    const { recentJobs = [] } = await storageGet();
    await storageSet({ recentJobs: [{ id: reply.job_id, kind, url, state: reply.state || "queued" }, ...recentJobs.filter((entry) => entry.id !== reply.job_id)].slice(0, 10) });
    notice(`Queued ${kind.toLowerCase()} job ${reply.job_id}.`);
    await refresh();
  } catch (error) { notice(connectionSetup.hidden ? error.message : "Dexo is not connected. Follow the setup steps above.", true); }
  finally {
    button.disabled = false;
    if (restoreFocus && document.activeElement === document.body) button.focus();
  }
}

collectButton.addEventListener("click", collectLinks);
addSelectedButton.addEventListener("click", addSelectedLinks);
pageButton.addEventListener("click", async () => {
  const tab = await activeTab();
  if (!tab?.url) return notice("No page URL is available in this tab.", true);
  await submit(tab.url, "enqueue_site", pageButton);
});
linkForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  await submit(urlInput.value.trim(), "enqueue", linkForm.querySelector("button"));
});
urlInput.addEventListener("input", () => urlInput.removeAttribute("aria-invalid"));
document.querySelector("#refresh").addEventListener("click", () => refresh().catch((error) => notice(error.message, true)));
handoffToggle.addEventListener("change", async () => {
  const restoreFocus = document.activeElement === handoffToggle;
  handoffToggle.disabled = true;
  try {
    if (handoffToggle.checked) {
      // Request the optional permission directly from this user gesture.
      const granted = await permissionRequest();
      if (!granted) throw new Error("Downloads permission was not granted; browser downloads continue normally.");
      await storageSet({ autoHandoff: true });
      handoffMessage.textContent = "New browser downloads will be sent to Dexo.";
    } else {
      await storageSet({ autoHandoff: false });
      await permissionRemove();
      handoffMessage.textContent = "Browser download handoff is off.";
    }
  } catch (error) {
    handoffToggle.checked = false;
    await storageSet({ autoHandoff: false });
    await permissionRemove();
    handoffMessage.textContent = error.message;
  } finally {
    handoffToggle.disabled = false;
    if (restoreFocus && document.activeElement === document.body) handoffToggle.focus();
  }
});

async function initHandoff() {
  const { autoHandoff = false } = await storageGet();
  const granted = await permissionContains();
  handoffToggle.checked = Boolean(autoHandoff && granted);
  if (autoHandoff && !granted) await storageSet({ autoHandoff: false });
}

initHandoff().catch((error) => { handoffToggle.checked = false; handoffMessage.textContent = error.message; });
refresh().catch((error) => notice(error.message, true));
retryConnection.addEventListener("click", checkConnection);
checkConnection();
