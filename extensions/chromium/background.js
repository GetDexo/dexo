const HOST = "net.getdexo.bridge";
const MENU_ID = "dexo-download-link";

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

function showResult(tabId, response, error, kind) {
  const ok = !error && response && response.ok;
  const target = tabId == null ? {} : { tabId };
  chrome.action.setBadgeText({ ...target, text: ok ? "OK" : "ERR" });
  chrome.action.setBadgeBackgroundColor({ ...target, color: ok ? "#16845b" : "#b42318" });
  chrome.action.setTitle({ ...target, title: ok ? `Dexo queued ${kind} job ${response.job_id}` : `Dexo: ${error || response?.error || "No response"}` });
  if (ok && response.job_id) chrome.storage.local.get({ recentJobs: [] }, ({ recentJobs }) => {
    const job = { id: response.job_id, kind, url: response.url, state: response.state || "queued" };
    chrome.storage.local.set({ recentJobs: [job, ...recentJobs.filter((entry) => entry.id !== job.id)].slice(0, 10) });
  });
}

function enqueue(tabId, url, type) {
  const kind = type === "enqueue_site" ? "site media" : "file";
  if (!/^https?:\/\//i.test(url || "")) {
    showResult(tabId, null, "Only HTTP and HTTPS links are supported", kind);
    return;
  }
  chrome.runtime.sendNativeMessage(HOST, { type, url }, (response) => {
    if (response) response.url = url;
    showResult(tabId, response, chrome.runtime.lastError?.message, kind);
  });
}

chrome.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl, "enqueue");
});
