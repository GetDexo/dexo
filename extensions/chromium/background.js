const HOST = "net.getdexo.bridge";
const MENU_ID = "dexo-download-link";

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

function showResult(tabId, response, error) {
  const ok = !error && response && response.ok;
  chrome.action.setBadgeText({ tabId, text: ok ? "OK" : "ERR" });
  chrome.action.setBadgeBackgroundColor({ tabId, color: ok ? "#16845b" : "#b42318" });
  chrome.action.setTitle({ tabId, title: ok ? `Dexo queued ${response.job_id}` : `Dexo: ${error || response?.error || "No response"}` });
}

function enqueue(tabId, url) {
  if (!/^https?:\/\//i.test(url || "")) {
    showResult(tabId, null, "Only HTTP and HTTPS links are supported");
    return;
  }
  chrome.runtime.sendNativeMessage(HOST, { type: "enqueue", url }, (response) => {
    showResult(tabId, response, chrome.runtime.lastError?.message);
  });
}

chrome.action.onClicked.addListener((tab) => enqueue(tab.id, tab.url));
chrome.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl);
});
