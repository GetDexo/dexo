const HOST = "net.getdexo.safari";
const MENU_ID = "dexo-download-link";

browser.runtime.onInstalled.addListener(() => {
  browser.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

function validQueueURL(value, torrent) {
  if (typeof value !== "string" || /[ \t\r\n]/.test(value)) return false;
  try {
    const parsed = new URL(value);
    if (torrent) {
      return parsed.protocol === "magnet:"
        && parsed.searchParams.getAll("xt").some((xt) => /^urn:btih:(?:[a-f0-9]{40}|[a-z2-7]{32})$/i.test(xt));
    }
    const authority = value.match(/^[a-z][a-z0-9+.-]*:\/\/([^/?#]*)/i)?.[1];
    return Boolean(authority && !authority.includes("@") && parsed.hostname)
      && ["http:", "https:", "ftp:", "ftps:", "ftpes:"].includes(parsed.protocol)
      && !parsed.hash && (!["ftp:", "ftps:", "ftpes:"].includes(parsed.protocol) || !parsed.search);
  } catch { return false; }
}

async function enqueue(tabId, url) {
  const target = tabId == null ? {} : { tabId };
  let response;
  let error;
  const torrent = /^magnet:/i.test(url || "");
  const kind = torrent ? "torrent" : "file";
  try {
    if (!validQueueURL(url, torrent)) throw new Error(torrent ? "A valid magnet link is required" : "A valid HTTP(S) or FTP(S) link is required");
    response = await browser.runtime.sendNativeMessage(HOST, { type: torrent ? "enqueue_torrent" : "enqueue", url });
    if (!response?.ok || !/^[0-9a-f]{12}$/.test(response.job_id || "") || !["queued", "running"].includes(response.state)) {
      throw new Error(response?.error || "Dexo did not confirm a queued job.");
    }
    const { recentJobs = [] } = await browser.storage.local.get({ recentJobs: [] });
    const job = { id: response.job_id, kind, url, state: response.state || "queued" };
    await browser.storage.local.set({ recentJobs: [job, ...recentJobs.filter((entry) => entry.id !== job.id)].slice(0, 10) });
  } catch (failure) { error = failure.message; }
  await browser.action.setBadgeText({ ...target, text: error ? "ERR" : "OK" });
  await browser.action.setBadgeBackgroundColor({ ...target, color: error ? "#b42318" : "#16845b" });
  await browser.action.setTitle({ ...target, title: error ? `Dexo: ${error}` : `Dexo queued ${kind} job ${response.job_id}` });
}

browser.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl);
});
