const HOST = "net.getdexo.bridge";
const MENU_ID = "dexo-download-link";

function setSavedToolbarIcon(theme) {
  if (theme !== "light" && theme !== "dark") return;
  const suffix = theme === "dark" ? "-dark" : "";
  const path = Object.fromEntries([16, 32, 48, 128].map((size) => [size, `icons/dexo-${size}${suffix}.png`]));
  chrome.action.setIcon({ path });
}

chrome.storage.local.get({ theme: "system" }, ({ theme }) => setSavedToolbarIcon(theme));
chrome.storage.onChanged?.addListener((changes, area) => {
  if (area === "local" && changes.theme) setSavedToolbarIcon(changes.theme.newValue);
});

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

function showResult(tabId, response, error, kind) {
  const ok = !error && confirmedQueueReply(response);
  const target = tabId == null ? {} : { tabId };
  chrome.action.setBadgeText({ ...target, text: ok ? "OK" : "ERR" });
  chrome.action.setBadgeBackgroundColor({ ...target, color: ok ? "#16845b" : "#b42318" });
  chrome.action.setTitle({ ...target, title: ok ? `Dexo queued ${kind} job ${response.job_id}` : `Dexo: ${error || response?.error || "Dexo did not confirm a queued job"}` });
  if (ok && response.job_id) chrome.storage.local.get({ recentJobs: [] }, ({ recentJobs }) => {
    const job = { id: response.job_id, kind, url: response.url, state: response.state || "queued" };
    chrome.storage.local.set({ recentJobs: [job, ...recentJobs.filter((entry) => entry.id !== job.id)].slice(0, 10) });
  });
}

function confirmedQueueReply(reply) {
  return reply?.ok === true && /^[0-9a-f]{12}$/.test(reply.job_id || "")
    && ["queued", "running"].includes(reply.state);
}

function validQueueURL(value, type) {
  if (typeof value !== "string" || /[ \t\r\n]/.test(value)) return false;
  try {
    const parsed = new URL(value);
    if (type === "enqueue_torrent") {
      return parsed.protocol === "magnet:"
        && parsed.searchParams.getAll("xt").some((xt) => /^urn:btih:(?:[a-f0-9]{40}|[a-z2-7]{32})$/i.test(xt));
    }
    const authority = value.match(/^[a-z][a-z0-9+.-]*:\/\/([^/?#]*)/i)?.[1];
    if (!authority || authority.includes("@") || !parsed.hostname) return false;
    if (type === "enqueue_site") return ["http:", "https:"].includes(parsed.protocol);
    return ["http:", "https:", "ftp:", "ftps:", "ftpes:"].includes(parsed.protocol)
      && !parsed.hash && (!["ftp:", "ftps:", "ftpes:"].includes(parsed.protocol) || !parsed.search);
  } catch { return false; }
}

function enqueue(tabId, url, type) {
  const kind = type === "enqueue_site" ? "site media" : type === "enqueue_torrent" ? "torrent" : "file";
  if (!validQueueURL(url, type)) {
    showResult(tabId, null, type === "enqueue_torrent" ? "A valid magnet link is required" : "A valid HTTP(S) or FTP(S) link is required", kind);
    return;
  }
  chrome.runtime.sendNativeMessage(HOST, { type, url }, (response) => {
    if (response) response.url = url;
    showResult(tabId, response, chrome.runtime.lastError?.message, kind);
  });
}

chrome.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl, /^magnet:\?/i.test(info.linkUrl || "") ? "enqueue_torrent" : "enqueue");
});

function handoffURL(item) {
  if (!Number.isInteger(item.id) || item.incognito || item.byExtensionId || item.state !== "in_progress" || (item.danger && item.danger !== "safe")) return null;
  const raw = item.finalUrl || item.url;
  return validQueueURL(raw, "enqueue_site") && !new URL(raw).hash ? raw : null;
}

const storage = (defaults) => new Promise((resolve) => chrome.storage.local.get(defaults, resolve));
const hasDownloadPermission = () => new Promise((resolve) => chrome.permissions.contains({ permissions: ["downloads"] }, resolve));
const currentDownload = (id) => new Promise((resolve) => chrome.downloads.search({ id }, (items) => resolve(items?.[0])));
const nativeFile = (url) => new Promise((resolve, reject) => chrome.runtime.sendNativeMessage(HOST, { type: "enqueue", url }, (reply) => {
  const error = chrome.runtime.lastError;
  if (error) reject(new Error(error.message));
  else resolve(reply);
}));
const cancelBrowserDownload = (id) => new Promise((resolve, reject) => chrome.downloads.cancel(id, () => {
  const error = chrome.runtime.lastError;
  if (error) reject(new Error(error.message));
  else resolve();
}));

async function handoffDownload(item) {
  const url = handoffURL(item);
  if (!url || !(await storage({ autoHandoff: false })).autoHandoff || !(await hasDownloadPermission())) return;
  const before = await currentDownload(item.id);
  if (before?.state !== "in_progress" || (before.danger && before.danger !== "safe")) return;
  let reply;
  try { reply = await nativeFile(url); }
  catch (error) { showResult(null, null, `Browser download continues: ${error.message}`, "file"); return; }
  if (!confirmedQueueReply(reply)) {
    showResult(null, null, `Browser download continues: ${reply?.error || "Dexo did not confirm a queued job"}`, "file");
    return;
  }
  reply.url = url;
  showResult(null, reply, null, "file");
  if (!(await storage({ autoHandoff: false })).autoHandoff) {
    showResult(null, null, "Browser download continued because handoff was turned off; Dexo also queued a copy", "file");
    return;
  }
  const current = await currentDownload(item.id);
  if (current?.state !== "in_progress" || (current.danger && current.danger !== "safe")) {
    showResult(null, null, "Browser download already finished; Dexo also queued a copy", "file");
    return;
  }
  try { await cancelBrowserDownload(item.id); }
  catch (error) { showResult(null, null, `Browser download may continue; Dexo also queued a copy: ${error.message}`, "file"); }
}

function onDownloadCreated(item) {
  handoffDownload(item).catch((error) => showResult(null, null, `Browser download continues: ${error.message}`, "file"));
}

function registerDownloadListener() {
  const event = chrome.downloads?.onCreated;
  if (event && !event.hasListener(onDownloadCreated)) event.addListener(onDownloadCreated);
}

// Register synchronously when available so a restarted MV3 worker receives events.
registerDownloadListener();
// An optional permission can expose the API only after the user grants it.
chrome.permissions.onAdded.addListener((grant) => {
  if (grant.permissions?.includes("downloads")) registerDownloadListener();
});
