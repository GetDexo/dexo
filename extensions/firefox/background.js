const HOST = "net.getdexo.bridge";
const MENU_ID = "dexo-download-link";

function setSavedToolbarIcon(theme) {
  if (theme !== "light" && theme !== "dark") return;
  const suffix = theme === "dark" ? "-dark" : "";
  const path = Object.fromEntries([16, 32, 48, 128].map((size) => [size, `icons/dexo-${size}${suffix}.png`]));
  browser.action.setIcon({ path }).catch(() => {});
}

browser.storage.local.get({ theme: "system" }).then(({ theme }) => setSavedToolbarIcon(theme)).catch(() => {});
browser.storage.onChanged?.addListener((changes, area) => {
  if (area === "local" && changes.theme) setSavedToolbarIcon(changes.theme.newValue);
});

browser.runtime.onInstalled.addListener(() => {
  browser.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

async function showResult(tabId, response, error, kind) {
  const ok = !error && response && response.ok;
  const target = tabId == null ? {} : { tabId };
  await browser.action.setBadgeText({ ...target, text: ok ? "OK" : "ERR" });
  await browser.action.setBadgeBackgroundColor({ ...target, color: ok ? "#16845b" : "#b42318" });
  await browser.action.setTitle({ ...target, title: ok ? `Dexo queued ${kind} job ${response.job_id}` : `Dexo: ${error || response?.error || "No response"}` });
  if (ok && response.job_id) {
    const { recentJobs = [] } = await browser.storage.local.get({ recentJobs: [] });
    const job = { id: response.job_id, kind, url: response.url, state: response.state || "queued" };
    await browser.storage.local.set({ recentJobs: [job, ...recentJobs.filter((entry) => entry.id !== job.id)].slice(0, 10) });
  }
}

async function enqueue(tabId, url, type) {
  const kind = type === "enqueue_site" ? "site media" : type === "enqueue_torrent" ? "torrent" : "file";
  if (type === "enqueue_torrent" ? !/^magnet:\?/i.test(url || "") : !/^(?:https?|ftp|ftps|ftpes):\/\//i.test(url || "")) {
    await showResult(tabId, null, type === "enqueue_torrent" ? "A magnet link is required" : "Only HTTP(S) and FTP(S) links are supported", kind);
    return;
  }
  try {
    const response = await browser.runtime.sendNativeMessage(HOST, { type, url });
    if (response) response.url = url;
    await showResult(tabId, response, null, kind);
  } catch (error) {
    await showResult(tabId, null, error.message, kind);
  }
}

browser.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl, /^magnet:\?/i.test(info.linkUrl || "") ? "enqueue_torrent" : "enqueue");
});

function handoffURL(item) {
  if (!Number.isInteger(item.id) || item.incognito || item.byExtensionId || item.state !== "in_progress" || (item.danger && item.danger !== "safe")) return null;
  try {
    const raw = item.finalUrl || item.url;
    const parsed = new URL(raw);
    if (!["http:", "https:"].includes(parsed.protocol) || parsed.username || parsed.password) return null;
    return raw;
  } catch { return null; }
}

async function handoffDownload(item) {
  const url = handoffURL(item);
  if (!url || !(await browser.storage.local.get({ autoHandoff: false })).autoHandoff || !(await browser.permissions.contains({ permissions: ["downloads"] }))) return;
  const [before] = await browser.downloads.search({ id: item.id });
  if (before?.state !== "in_progress" || (before.danger && before.danger !== "safe")) return;
  let reply;
  try { reply = await browser.runtime.sendNativeMessage(HOST, { type: "enqueue", url }); }
  catch (error) { await showResult(null, null, `Browser download continues: ${error.message}`, "file"); return; }
  if (!reply?.ok || !/^[0-9a-f]{12}$/.test(reply.job_id || "") || !["queued", "running"].includes(reply.state)) {
    await showResult(null, null, `Browser download continues: ${reply?.error || "Dexo did not confirm a queued job"}`, "file");
    return;
  }
  reply.url = url;
  await showResult(null, reply, null, "file");
  if (!(await browser.storage.local.get({ autoHandoff: false })).autoHandoff) {
    await showResult(null, null, "Browser download continued because handoff was turned off; Dexo also queued a copy", "file");
    return;
  }
  const [current] = await browser.downloads.search({ id: item.id });
  if (current?.state !== "in_progress" || (current.danger && current.danger !== "safe")) {
    await showResult(null, null, "Browser download already finished; Dexo also queued a copy", "file");
    return;
  }
  try { await browser.downloads.cancel(item.id); }
  catch (error) { await showResult(null, null, `Browser download may continue; Dexo also queued a copy: ${error.message}`, "file"); }
}

function onDownloadCreated(item) {
  handoffDownload(item).catch((error) => showResult(null, null, `Browser download continues: ${error.message}`, "file"));
}

function registerDownloadListener() {
  const event = browser.downloads?.onCreated;
  if (event && !event.hasListener(onDownloadCreated)) event.addListener(onDownloadCreated);
}

registerDownloadListener();
browser.permissions.onAdded.addListener((grant) => {
  if (grant.permissions?.includes("downloads")) registerDownloadListener();
});
