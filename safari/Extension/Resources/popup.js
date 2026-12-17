const HOST = "net.getdexo.safari";
const api = globalThis.browser || chrome;
const isFirefox = Boolean(globalThis.browser);
const message = document.querySelector("#message");
const jobs = document.querySelector("#jobs");
const pageButton = document.querySelector("#page");
const linkForm = document.querySelector("#link-form");
const urlInput = document.querySelector("#url");
const connectionSetup = document.querySelector("#connection-setup");
const connectionStatus = document.querySelector("#connection-status");
const retryConnection = document.querySelector("#retry-connection");

function showConnectionSetup() {
  connectionSetup.hidden = false;
  connectionStatus.textContent = "Safari cannot reach Dexo yet. Check the app and token setup, then retry.";
}

function hideConnectionSetup() {
  connectionSetup.hidden = true;
  connectionStatus.textContent = "";
}

function native(request) {
  if (isFirefox) return api.runtime.sendNativeMessage(HOST, request);
  return new Promise((resolve, reject) => api.runtime.sendNativeMessage(HOST, request, (response) => {
    const error = api.runtime.lastError;
    if (error) reject(new Error(error.message));
    else resolve(response);
  }));
}

async function checkConnection() {
  const restoreFocus = document.activeElement === retryConnection;
  retryConnection.disabled = true;
  try {
    const reply = await native({ type: "ping" });
    if (!reply?.ok) throw new Error(reply?.error || "Dexo did not answer.");
    hideConnectionSetup();
  } catch { showConnectionSetup(); }
  finally {
    retryConnection.disabled = false;
    if (restoreFocus && document.activeElement === document.body) (connectionSetup.hidden ? pageButton : retryConnection).focus();
  }
}

function storageGet() {
  if (isFirefox) return api.storage.local.get({ recentJobs: [] });
  return new Promise((resolve) => api.storage.local.get({ recentJobs: [] }, resolve));
}

function storageSet(value) {
  if (isFirefox) return api.storage.local.set(value);
  return new Promise((resolve) => api.storage.local.set(value, resolve));
}

function activeTab() {
  if (isFirefox) return api.tabs.query({ active: true, currentWindow: true }).then((tabs) => tabs[0]);
  return new Promise((resolve) => api.tabs.query({ active: true, currentWindow: true }, (tabs) => resolve(tabs[0])));
}

function notice(text, error = false) {
  message.textContent = text;
  message.classList.toggle("error", error);
}

function validURL(value) {
  try { return ["http:", "https:"].includes(new URL(value).protocol); }
  catch { return false; }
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
  const updated = await Promise.all(recentJobs.map(async (job) => {
    try {
      const reply = await native({ type: "status", id: job.id });
      return reply?.ok && reply.job_id === job.id && ["queued", "running", "paused", "completed", "failed", "canceled"].includes(reply.state)
        ? { ...job, state: reply.state } : job;
    } catch { return job; }
  }));
  const latest = (await storageGet()).recentJobs || [];
  const states = new Map(updated.map((job) => [job.id, job.state]));
  const merged = latest.map((job) => ({ ...job, state: states.get(job.id) || job.state }));
  await storageSet({ recentJobs: merged });
  render(merged);
}

async function submit(url, type, button) {
  if (type === "enqueue_torrent" ? !/^magnet:\?/i.test(url) : !validURL(url)) {
    return notice(type === "enqueue_torrent" ? "Enter a magnet link." : "Enter an HTTP or HTTPS URL.", true);
  }
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  notice("Sending to Dexo…");
  try {
    const reply = await native({ type, url });
    if (!reply?.ok || !/^[0-9a-f]{12}$/.test(reply.job_id || "") || !["queued", "running"].includes(reply.state)) {
      throw new Error(reply?.error || "Dexo did not confirm a queued job.");
    }
    const kind = type === "enqueue_site" ? "Site media" : type === "enqueue_torrent" ? "Torrent" : "File";
    const { recentJobs = [] } = await storageGet();
    await storageSet({ recentJobs: [{ id: reply.job_id, kind, url, state: reply.state || "queued" }, ...recentJobs.filter((entry) => entry.id !== reply.job_id)].slice(0, 10) });
    notice(`Queued ${kind.toLowerCase()} job ${reply.job_id}.`);
    await refresh();
  } catch (error) { notice(error.message, true); }
  finally {
    button.disabled = false;
    if (restoreFocus && document.activeElement === document.body) button.focus();
  }
}

pageButton.addEventListener("click", async () => {
  const tab = await activeTab();
  if (!tab?.url) return notice("No page URL is available in this tab.", true);
  await submit(tab.url, "enqueue_site", pageButton);
});
linkForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const url = urlInput.value.trim();
  await submit(url, /^magnet:\?/i.test(url) ? "enqueue_torrent" : "enqueue", linkForm.querySelector("button"));
});
document.querySelector("#refresh").addEventListener("click", () => refresh().catch((error) => notice(error.message, true)));
retryConnection.addEventListener("click", checkConnection);
checkConnection();
refresh().catch((error) => notice(error.message, true));
