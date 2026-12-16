const HOST = "net.getdexo.bridge";
const MENU_ID = "dexo-download-link";

browser.runtime.onInstalled.addListener(() => {
  browser.contextMenus.create({ id: MENU_ID, title: "Download link with Dexo", contexts: ["link"] });
});

async function showResult(tabId, response, error) {
  const ok = !error && response && response.ok;
  await browser.action.setBadgeText({ tabId, text: ok ? "OK" : "ERR" });
  await browser.action.setBadgeBackgroundColor({ tabId, color: ok ? "#16845b" : "#b42318" });
  await browser.action.setTitle({ tabId, title: ok ? `Dexo queued ${response.job_id}` : `Dexo: ${error || response?.error || "No response"}` });
}

async function enqueue(tabId, url) {
  if (!/^https?:\/\//i.test(url || "")) {
    await showResult(tabId, null, "Only HTTP and HTTPS links are supported");
    return;
  }
  try {
    const response = await browser.runtime.sendNativeMessage(HOST, { type: "enqueue", url });
    await showResult(tabId, response, null);
  } catch (error) {
    await showResult(tabId, null, error.message);
  }
}

browser.action.onClicked.addListener((tab) => enqueue(tab.id, tab.url));
browser.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId === MENU_ID) enqueue(tab?.id, info.linkUrl);
});
