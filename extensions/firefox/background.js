const HOST = "net.getdexo.bridge";
const MENU_ID = "dexo-download-link";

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
  const kind = type === "enqueue_site" ? "site media" : "file";
  if (!/^https?:\/\//i.test(url || "")) {
    await showResult(tabId, null, "Only HTTP and HTTPS links are supported", kind);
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
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl, "enqueue");
});
