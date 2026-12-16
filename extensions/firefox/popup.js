const HOST = "net.getdexo.bridge";
const api = globalThis.browser || chrome;
const isFirefox = Boolean(globalThis.browser);
const message = document.querySelector("#message");
const jobs = document.querySelector("#jobs");
const pageButton = document.querySelector("#page");
const linkForm = document.querySelector("#link-form");
const urlInput = document.querySelector("#url");
const handoffToggle = document.querySelector("#auto-handoff");
const handoffMessage = document.querySelector("#handoff-message");

function native(request) {
  if (isFirefox) return api.runtime.sendNativeMessage(HOST, request);
  return new Promise((resolve, reject) => api.runtime.sendNativeMessage(HOST, request, (response) => {
    const error = api.runtime.lastError;
    if (error) reject(new Error(error.message));
    else resolve(response);
  }));
}

function storageGet() {
  if (isFirefox) return api.storage.local.get({ recentJobs: [], autoHandoff: false });
  return new Promise((resolve) => api.storage.local.get({ recentJobs: [], autoHandoff: false }, resolve));
}

function storageSet(value) {
  if (isFirefox) return api.storage.local.set(value);
  return new Promise((resolve) => api.storage.local.set(value, resolve));
}

function activeTab() {
  if (isFirefox) return api.tabs.query({ active: true, currentWindow: true }).then((tabs) => tabs[0]);
  return new Promise((resolve) => api.tabs.query({ active: true, currentWindow: true }, (tabs) => resolve(tabs[0])));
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
      return reply?.ok ? { ...job, state: reply.state } : job;
    } catch { return job; }
  }));
  const latest = (await storageGet()).recentJobs || [];
  const states = new Map(updated.map((job) => [job.id, job.state]));
  const merged = latest.map((job) => ({ ...job, state: states.get(job.id) || job.state }));
  await storageSet({ recentJobs: merged });
  render(merged);
}

async function submit(url, type, button) {
  if (!validURL(url)) return notice("Enter an HTTP or HTTPS URL.", true);
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  notice("Sending to Dexo…");
  try {
    const reply = await native({ type, url });
    if (!reply?.ok) throw new Error(reply?.error || "Dexo did not respond.");
    const kind = type === "enqueue_site" ? "Site media" : "File";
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
  await submit(urlInput.value.trim(), "enqueue", linkForm.querySelector("button"));
});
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
