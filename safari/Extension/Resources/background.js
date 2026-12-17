const HOST = "net.getdexo.safari";
const MENU_ID = "dexo-download-link";

browser.runtime.onInstalled.addListener(() => {
  browser.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

async function enqueue(tabId, url) {
  const target = tabId == null ? {} : { tabId };
  let response;
  let error;
  const torrent = /^magnet:\?/i.test(url || "");
  const kind = torrent ? "torrent" : "file";
  try {
    if (!torrent && !/^(?:https?|ftp|ftps|ftpes):\/\//i.test(url || "")) throw new Error("Only HTTP(S), FTP(S), FTPES, and magnet links are supported");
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
