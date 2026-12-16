const HOST = "net.getdexo.bridge";
const MENU_ID = "dexo-download-link";

browser.runtime.onInstalled.addListener(() => {
  browser.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

async function showResult(tabId, response, error, kind) {
  const ok = !error && response && response.ok;
  await browser.action.setBadgeText({ tabId, text: ok ? "OK" : "ERR" });
  await browser.action.setBadgeBackgroundColor({ tabId, color: ok ? "#16845b" : "#b42318" });
  await browser.action.setTitle({ tabId, title: ok ? `Dexo queued ${kind} job ${response.job_id}` : `Dexo: ${error || response?.error || "No response"}` });
}

async function enqueue(tabId, url, type) {
  const kind = type === "enqueue_site" ? "site media" : "file";
  if (!/^https?:\/\//i.test(url || "")) {
    await showResult(tabId, null, "Only HTTP and HTTPS links are supported", kind);
    return;
  }
  try {
    const response = await browser.runtime.sendNativeMessage(HOST, { type, url });
    await showResult(tabId, response, null, kind);
  } catch (error) {
    await showResult(tabId, null, error.message, kind);
  }
}

browser.action.onClicked.addListener((tab) => enqueue(tab.id, tab.url, "enqueue_site"));
browser.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl, "enqueue");
});
