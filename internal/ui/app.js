const launchCode = DexoBootstrap.launchCode();
let token = sessionStorage.getItem("dexoToken");
const jobsNode = document.getElementById("jobs");
const listMessage = document.getElementById("list-message");
const queueCount = document.getElementById("queue-count");
const queueNewer = document.getElementById("queue-newer");
const queueOlder = document.getElementById("queue-older");
const queueSearch = document.getElementById("queue-search");
const formMessage = document.getElementById("form-message");
const form = document.getElementById("add-form");
const batchForm = document.getElementById("batch-form");
const batchMessage = document.getElementById("batch-message");
const batchResults = document.getElementById("batch-results");
const settingsForm = document.getElementById("settings-form");
const settingsMessage = document.getElementById("settings-message");
const checkUpdateButton = document.getElementById("check-update");
const installUpdateButton = document.getElementById("install-update");
const updateMessage = document.getElementById("update-message");
const updateRelease = document.getElementById("update-release");
let checkedUpdateVersion = "";
let refreshSerial = 0;
let announceQueueRefresh = false;
let renderedJobs = "";
const queuePageSize = 100;
let queuePage = 0;
const torrentMessage = document.getElementById("torrent-files-message");
const torrentList = document.getElementById("torrent-file-list");
let torrentPreview = null;

function clearTorrentPreview() {
  torrentPreview = null;
  torrentList.replaceChildren();
  document.getElementById("torrent-selection").classList.add("hidden");
  setMessage(torrentMessage, "All files download by default. Inspect a magnet or local .torrent file to choose a subset.");
}

function setMessage(node, text, error = false) {
  node.textContent = text;
  node.classList.toggle("error", error);
  node.setAttribute("aria-live", error ? "assertive" : "polite");
}

function restoreButtonFocus(button, hadFocus) {
  if (hadFocus && !button.disabled && button.isConnected && document.activeElement === document.body) button.focus();
}

function scheduledTime(value) {
  if (!value) return "";
  const when = new Date(value);
  const delay = when.getTime() - Date.now();
  if (!Number.isFinite(delay) || delay <= 0 || delay > 365 * 24 * 60 * 60 * 1000) throw new Error("Choose a start time within the next 365 days.");
  return when.toISOString();
}

function setConnected(connected) {
  document.getElementById("auth-message").classList.toggle("hidden", connected);
  for (const current of [form, batchForm, settingsForm]) current.querySelectorAll("input, button, select, textarea").forEach((element) => { element.disabled = !connected; });
  const mediaSite = connected && form.elements.type.value === "site" && !form.elements.metadataOnly.checked;
  form.elements.format.disabled = !mediaSite;
  form.elements.audioFormat.disabled = !mediaSite;
  form.elements.subtitleLang.disabled = !mediaSite;
  form.elements.subtitleFormat.disabled = !mediaSite;
  form.elements.autoSubtitles.disabled = !mediaSite;
  form.elements.metadataOnly.disabled = !connected || form.elements.type.value !== "site";
  form.elements.cookieBrowser.disabled = !connected || form.elements.type.value !== "site";
  document.getElementById("list-formats").disabled = !mediaSite;
  document.getElementById("refresh").disabled = !connected;
  checkUpdateButton.disabled = !connected;
  installUpdateButton.disabled = !connected;
  form.elements.mirrors.disabled = !DexoMirrors.available(form.elements.type.value, connected);
  document.getElementById("category-filter").disabled = !connected;
  queueSearch.disabled = !connected;
  document.getElementById("show-all").disabled = !connected;
  updateType();
}

async function api(path, options = {}) {
  const response = await fetch(path, {
    method: options.method || "GET",
    headers: { Authorization: `Bearer ${token}`, ...(options.body ? { "Content-Type": "application/json" } : {}) },
    body: options.body ? JSON.stringify(options.body) : undefined,
    credentials: "omit",
    cache: "no-store",
    mode: "same-origin",
    referrerPolicy: "no-referrer",
  });
  if (response.status === 401) {
    sessionStorage.removeItem("dexoToken");
    token = null;
    setConnected(false);
    throw new Error("Connection expired. Open this page again with dxo ui.");
  }
  if (!response.ok) throw new Error((await response.text()).trim() || `Request failed (${response.status})`);
  return response.status === 204 ? null : response.json();
}

function textElement(tag, className, value) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.textContent = value;
  return node;
}

function actionButton(label, action, id, filename, dangerous = false) {
  const button = textElement("button", dangerous ? "danger" : "", label);
  button.type = "button";
  button.dataset.jobAction = action;
  button.setAttribute("aria-label", `${label} ${filename}, job ${id}`);
  button.addEventListener("click", async () => {
    const restoreFocus = document.activeElement === button;
    button.disabled = true;
    try {
      if (action === "rm") await api(`/v1/jobs/${encodeURIComponent(id)}`, { method: "DELETE" });
      else await api(`/v1/jobs/${encodeURIComponent(id)}/${action}`, { method: "POST" });
      setMessage(listMessage, `${{ pause: "Paused", resume: "Resumed", retry: "Retrying", cancel: "Canceled", rm: "Removed" }[action]} job ${id}.${action === "rm" ? " Downloaded files were kept." : ""}`);
      await refresh();
      if (restoreFocus) {
        const row = [...jobsNode.querySelectorAll("[data-job-id]")].find(node => node.dataset.jobId === id);
        (row?.querySelector("button") || jobsNode).focus();
      }
    } catch (error) {
      setMessage(listMessage, error.message, true);
    } finally {
      button.disabled = false;
      if (restoreFocus && button.isConnected) button.focus();
    }
  });
  return button;
}

function recoveryButton(job) {
  const button = textElement("button", "", "Recover legacy torrent");
  button.type = "button";
  button.addEventListener("click", async () => {
    const expected = `${job.output.replace(/[\\/]$/, "")}/${job.id}`;
    const legacyRoot = window.prompt(`Confirm the exact old torrent directory by entering this path:\n${expected}`, expected);
    if (legacyRoot === null) return;
    if (legacyRoot !== expected) { setMessage(listMessage, "The confirmed legacy directory did not match this job.", true); return; }
    const destinationDir = window.prompt("Enter an existing, different output directory with enough free space for a full copy. The old files will be kept.");
    if (!destinationDir) return;
    button.disabled = true;
    try {
      await api(`/v1/jobs/${encodeURIComponent(job.id)}/recover`, { method: "POST", body: { legacy_root: legacyRoot, destination_dir: destinationDir } });
      setMessage(listMessage, `Copied ${job.id}. Resume it to verify pieces and continue. Original files were kept.`);
      await refresh();
    } catch (error) { setMessage(listMessage, error.message, true); }
    finally { button.disabled = false; }
  });
  return button;
}

function syncJobDynamic(row, job, filename) {
  const progress = row.querySelector(".job-progress");
  const done = Number(job.bytes_done || 0);
  const total = Number(job.total_bytes || 0);
  if (done > 0 || total > 0) {
    const scope = job.type === "site" ? "Current media: " : "";
    const label = scope + (total > 0 ? `${done.toLocaleString()} / ${total.toLocaleString()} bytes (${Math.floor(done / total * 100)}%)` : `${done.toLocaleString()} bytes received`);
    let text = progress.querySelector(".progress-label");
    if (!text) {
      text = textElement("p", "progress-label", "");
      progress.append(text);
    }
    if (text.textContent !== label) text.textContent = label;
    let bar = progress.querySelector(".progress-bar");
    if (total > 0) {
      if (!bar) {
        bar = document.createElement("progress");
        bar.className = "progress-bar";
        bar.setAttribute("aria-label", `${job.type === "site" ? "Current media progress" : "Download progress"} for ${filename}, job ${job.id}`);
        progress.append(bar);
      }
      bar.max = total;
      bar.value = Math.min(done, total);
      bar.setAttribute("aria-valuetext", label);
    } else if (bar) bar.remove();
  } else progress.replaceChildren();
  const updated = row.querySelector("[data-job-updated]");
  if (updated) updated.textContent = `Updated: ${new Date(job.updated_at).toLocaleString()}`;
}

function jobCard(job) {
  const row = textElement("article", "job", "");
  row.dataset.jobId = job.id;
  const content = document.createElement("div");
  const title = textElement("div", "job-title", "");
  const filename = job.type === "site" ? (new URL(job.url)).hostname : job.type === "metalink" ? ((new URL(job.url)).pathname.split("/").pop() || "Metalink") : job.type === "torrent" ? (job.url.startsWith("magnet:") ? (new URL(job.url)).searchParams.get("dn") || "Magnet download" : job.url.split(/[\\/]/).pop() || "Torrent") : (job.output.split(/[\\/]/).pop() || job.output);
  const heading = textElement("h3", "job-name", filename);
  heading.id = `job-${job.id}`;
  row.setAttribute("aria-labelledby", heading.id);
  title.append(heading);
  title.append(textElement("span", `badge ${job.state}`, job.state));
  if (job.category) title.append(textElement("span", "badge category", job.category));
  content.append(title);
  const meta = textElement("p", "job-meta", "");
  for (const value of [job.id, job.type || "file", job.output, job.url]) meta.append(textElement("span", "", value));
  content.append(meta);
  const progress = textElement("div", "job-progress", "");
  content.append(progress);
  const details = document.createElement("details");
  details.className = "job-details";
  const summary = textElement("summary", "", "Details");
  summary.setAttribute("aria-label", `Details for ${filename}, job ${job.id}`);
  details.append(summary);
  const lines = textElement("div", "", "");
  for (const [label, value] of [
    ["Connections", job.type === "site" ? "Managed by yt-dlp" : job.type === "torrent" ? "Managed by BitTorrent" : String(job.parts)],
    ["Added", new Date(job.created_at).toLocaleString()],
    ["Updated", new Date(job.updated_at).toLocaleString()],
    ...(job.not_before ? [["Start after", new Date(job.not_before).toLocaleString()]] : []),
    ...(job.sha256 ? [["Expected SHA-256", job.sha256]] : []),
    ...(job.format ? [["Site format", job.format]] : []),
    ...(job.audio_format ? [["Audio format", job.audio_format]] : []),
    ...(job.subtitle_lang ? [["Subtitle language", job.subtitle_lang]] : []),
    ...(job.subtitle_format ? [["Subtitle format", job.subtitle_format]] : []),
    ...(job.auto_subtitles ? [["Generated captions", "Included"]] : []),
    ...(job.metadata_only ? [["Job mode", "Metadata JSON only"]] : []),
    ...(job.cookies_from_browser ? [["Signed-in browser", job.cookies_from_browser]] : []),
    ...(job.proxy_url ? [["HTTP proxy", job.proxy_url]] : []),
    ...DexoQueue.inspectDetails(job),
  ]) {
    const line = textElement("p", "", `${label}: ${value}`);
    if (label === "Updated") line.dataset.jobUpdated = "";
    lines.append(line);
  }
  for (const mirror of job.mirrors || []) lines.append(textElement("p", "", `Mirror: ${mirror}`));
  for (const file of job.files || []) lines.append(textElement("p", "", `Downloaded: ${file}`));
  for (const file of job.metalink || []) lines.append(textElement("p", "", `Manifest file: ${file.name}${file.sha256 ? " · SHA-256 expected" : " · size expected"}`));
  details.append(lines);
  content.append(details);
  if (job.error) content.append(textElement("p", "job-error", job.error));
  const actions = textElement("div", "job-actions", "");
  if (["queued", "running"].includes(job.state)) actions.append(actionButton("Pause", "pause", job.id, filename));
  if (job.state === "paused") actions.append(actionButton("Resume", "resume", job.id, filename));
  if (job.state === "failed") actions.append(actionButton("Retry", "retry", job.id, filename));
  if (job.type === "torrent" && ["paused", "failed"].includes(job.state) && /ownership cannot be verified/.test(job.error || "")) actions.append(recoveryButton(job));
  if (["queued", "running", "paused"].includes(job.state)) actions.append(actionButton("Cancel", "cancel", job.id, filename, true));
  if (["completed", "failed", "canceled"].includes(job.state)) actions.append(actionButton("Remove from history", "rm", job.id, filename, true));
  row.append(content, actions);
  syncJobDynamic(row, job, filename);
  return row;
}

async function refresh() {
  if (!token) return;
  const serial = ++refreshSerial;
  try {
    const all = document.getElementById("show-all").checked;
    const jobs = await api(`/v1/jobs${all ? "?all=true" : ""}`);
    if (serial !== refreshSerial) return;
    const focused = jobsNode.contains(document.activeElement) ? {
      id: document.activeElement.closest("[data-job-id]")?.dataset.jobId,
      action: document.activeElement.dataset.jobAction,
      summary: document.activeElement.tagName === "SUMMARY",
    } : null;
    const openDetails = new Set([...jobsNode.querySelectorAll(".job-details[open]")].map(node => node.closest("[data-job-id]").dataset.jobId));
    const categoryFilter = document.getElementById("category-filter");
    const selected = categoryFilter.value;
    const categories = [...new Set(jobs.map(job => job.category || ""))].sort((a, b) => a.localeCompare(b));
    const options = [new Option("All categories", ""), ...categories.map(category => new Option(category || "Uncategorized", category ? `category:${category}` : "uncategorized"))];
    if (options.length !== categoryFilter.options.length || options.some((option, index) => option.value !== categoryFilter.options[index].value || option.text !== categoryFilter.options[index].text)) {
      categoryFilter.replaceChildren(...options);
      categoryFilter.value = selected;
      if (categoryFilter.selectedIndex < 0) categoryFilter.value = "";
    }
    const filtered = DexoQueue.filter(jobs, categoryFilter.value, queueSearch.value);
    // New jobs stay visible by default. Render one fixed-size page so polling
    // never grows a multi-thousand-card DOM, even after paging through history.
    const pageCount = Math.max(1, Math.ceil(filtered.length / queuePageSize));
    queuePage = Math.min(queuePage, pageCount - 1);
    const end = filtered.length - queuePage * queuePageSize;
    const start = Math.max(0, end - queuePageSize);
    const visible = filtered.slice(start, end).reverse();
    queueNewer.classList.toggle("hidden", queuePage === 0);
    queueOlder.classList.toggle("hidden", queuePage >= pageCount - 1);
    const narrowed = Boolean(categoryFilter.value || queueSearch.value.trim());
    const count = pageCount === 1
      ? `${visible.length} ${narrowed ? "matching " : ""}job${visible.length === 1 ? "" : "s"} shown${visible.length ? ", newest first" : ""}`
      : `${visible.length} of ${filtered.length} ${narrowed ? "matching " : ""}jobs shown, page ${queuePage + 1} of ${pageCount}, newest first`;
    if (queueCount.textContent !== count) queueCount.textContent = count;
    if (announceQueueRefresh) {
      announceQueueRefresh = false;
      setMessage(listMessage, `Queue refreshed. ${count}.`);
    }
    // Byte counters and timestamps update often. Keep existing controls in the
    // DOM so a focused action is not replaced and announced on every poll.
    const snapshot = JSON.stringify(visible.map(({ bytes_done, total_bytes, updated_at, ...job }) => job));
    if (snapshot === renderedJobs) {
      const cardsByID = new Map([...jobsNode.querySelectorAll("[data-job-id]")].map(card => [card.dataset.jobId, card]));
      for (const job of visible) {
        const card = cardsByID.get(job.id);
        if (card) syncJobDynamic(card, job, card.querySelector(".job-name").textContent);
      }
      return;
    }
    const cards = visible.map(jobCard);
    for (const card of cards) card.querySelector(".job-details").open = openDetails.has(card.dataset.jobId);
    jobsNode.replaceChildren(...cards);
    renderedJobs = snapshot;
    if (!visible.length) jobsNode.append(textElement("div", "empty", jobs.length ? "No downloads match these filters." : "No downloads yet. Add one above."));
    if (focused) {
      const card = cards.find(node => node.dataset.jobId === focused.id);
      const target = focused.summary ? card?.querySelector("summary") : [...(card?.querySelectorAll("[data-job-action]") || [])].find(node => node.dataset.jobAction === focused.action);
      // A CLI or another UI can change this job while its old action has
      // keyboard focus. Keep focus on the same job's next available control.
      (target || card?.querySelector("[data-job-action]") || card?.querySelector("summary") || jobsNode).focus();
    }
  } catch (error) {
    announceQueueRefresh = false;
    setMessage(listMessage, error.message, true);
  }
}

function updateAuthFields() {
  const authType = ["file", "ftps", "ftpes"].includes(form.elements.type.value);
  const available = authType && Boolean(token);
  document.getElementById("auth-field").classList.toggle("hidden", !authType);
  document.getElementById("auth-label").textContent = ["ftps", "ftpes"].includes(form.elements.type.value) ? "This FTPS file needs a username and password" : "This HTTPS file needs a username and password";
  document.getElementById("auth-help").textContent = ["ftps", "ftpes"].includes(form.elements.type.value) ? "Credentials go to your device's native vault. Both FTP connections use TLS." : "Credentials go to your device's native vault. Mirrors receive no credentials.";
  form.elements.authBasic.disabled = !available;
  const active = available && form.elements.authBasic.checked;
  document.getElementById("auth-inputs").classList.toggle("hidden", !active);
  for (const field of [form.elements.authUsername, form.elements.authPassword]) {
    field.disabled = !active;
    field.required = active;
    if (!active) field.value = "";
  }
  if (!available) form.elements.authBasic.checked = false;
}

function updateType() {
  const site = form.elements.type.value === "site";
  const mediaSite = site && !form.elements.metadataOnly.checked;
  const metalink = form.elements.type.value === "metalink";
  const torrent = form.elements.type.value === "torrent";
  const ftp = form.elements.type.value === "ftp";
  const ftps = form.elements.type.value === "ftps";
  const ftpes = form.elements.type.value === "ftpes";
  const sftp = form.elements.type.value === "sftp";
  const remote = ftp || ftps || ftpes || sftp;
  document.getElementById("output-label").textContent = site || metalink || torrent ? "Output folder" : "Save as";
  document.getElementById("output-help").textContent = site ? "Enter an existing folder on this computer. yt-dlp must be installed." : metalink ? "Enter an existing folder. Dexo reads the manifest and verifies its listed files." : torrent ? "Enter an existing folder. Dexo creates a job-specific folder inside it." : ftp ? "Enter a full file path. Anonymous FTP only; embedded credentials are rejected." : ftps ? "Enter a full file path. Use ftps://host/file; credentials stay in your native vault." : ftpes ? "Enter a full file path. Use ftpes://host/file for an AUTH TLS server; credentials stay in your native vault." : sftp ? "Enter a full file path. Use sftp://user@host/path with a loaded SSH agent and trusted known_hosts entry." : "Leave blank for a unique filename in Downloads, or enter a full path. Existing files are protected.";
  form.elements.output.placeholder = site || metalink || torrent ? "/path/to/Downloads" : remote ? "/path/to/Downloads/archive.zip" : "Optional: /path/to/Downloads/archive.zip";
  form.elements.output.required = site || metalink || torrent || remote;
  document.getElementById("url-label").textContent = torrent ? "Magnet link or local .torrent file" : "Download URL";
  form.elements.url.type = torrent ? "text" : "url";
  form.elements.url.placeholder = torrent ? "magnet:?xt=urn:btih:… or /path/to/file.torrent" : "https://example.com/archive.zip";
  document.getElementById("parts-field").classList.toggle("hidden", site || torrent || remote);
  document.getElementById("playlist-field").classList.toggle("hidden", !site);
  document.getElementById("metadata-only-field").classList.toggle("hidden", !site);
  document.getElementById("site-cookies-field").classList.toggle("hidden", !site);
  document.getElementById("audio-format-field").classList.toggle("hidden", !mediaSite);
  document.getElementById("subtitle-field").classList.toggle("hidden", !mediaSite);
  document.getElementById("format-field").classList.toggle("hidden", !mediaSite);
  document.getElementById("torrent-files-field").classList.toggle("hidden", !torrent);
  document.getElementById("inspect-torrent").disabled = !torrent || !token;
  if (!torrent) clearTorrentPreview();
  form.elements.format.disabled = !mediaSite || !token;
  form.elements.audioFormat.disabled = !mediaSite || !token;
  form.elements.subtitleLang.disabled = !mediaSite || !token;
  form.elements.subtitleFormat.disabled = !mediaSite || !token;
  form.elements.autoSubtitles.disabled = !mediaSite || !token;
  form.elements.metadataOnly.disabled = !site || !token;
  form.elements.cookieBrowser.disabled = !site || !token;
  document.getElementById("list-formats").disabled = !mediaSite || !token;
  document.getElementById("sha256-field").classList.toggle("hidden", site || metalink || torrent || remote);
  document.getElementById("bandwidth-field").classList.toggle("hidden", site || torrent || remote);
  document.getElementById("proxy-field").classList.toggle("hidden", site || torrent || remote);
  document.getElementById("mirrors-field").classList.toggle("hidden", site || metalink || torrent || remote);
  form.elements.mirrors.disabled = !DexoMirrors.available(form.elements.type.value, token);
  // Hidden controls still participate in native constraint validation. An
  // invalid value left in another download type must not block submission of
  // this type with an invisible, unfocusable browser error.
  form.elements.parts.disabled = !token || site || torrent || remote;
  form.elements.sha256.disabled = !token || site || metalink || torrent || remote;
  form.elements.limitBps.disabled = !token || site || torrent || remote;
  form.elements.proxyUrl.disabled = !token || site || torrent || remote;
  form.elements.parts.required = !site && !torrent && !remote;
  updateAuthFields();
}

form.elements.type.addEventListener("change", updateType);
form.elements.metadataOnly.addEventListener("change", updateType);
form.elements.authBasic.addEventListener("change", updateAuthFields);
updateType();

const addCard = document.querySelector(".add-card");
addCard.addEventListener("dragover", (event) => {
  const types = [...(event.dataTransfer?.types || [])];
  if (!types.some(type => ["text/uri-list", "text/plain", "Files"].includes(type))) return;
  event.preventDefault();
  event.dataTransfer.dropEffect = types.includes("Files") ? "none" : "copy";
  addCard.classList.toggle("drag-over", !types.includes("Files"));
});
addCard.addEventListener("dragleave", (event) => {
  if (!addCard.contains(event.relatedTarget)) addCard.classList.remove("drag-over");
});
addCard.addEventListener("drop", (event) => {
  event.preventDefault();
  addCard.classList.remove("drag-over");
  if (form.elements.url.disabled) return setMessage(formMessage, "Connect to Dexo before adding a link.", true);
  try {
    const dropped = DexoDrop.urls(event.dataTransfer);
    if (dropped.kind === "batch") {
      const current = batchForm.elements.urls.value.trim();
      const combined = current ? `${current}\n${dropped.value}` : dropped.value;
      DexoBatch.parse(combined);
      batchForm.elements.urls.value = combined;
      batchForm.elements.urls.focus();
      setMessage(batchMessage, `Added ${dropped.count} links to the batch form. Review them and choose an output folder before adding.`);
      setMessage(formMessage, "");
      return;
    }
    if (dropped.kind === "magnet") form.elements.type.value = "torrent";
    else if (!["site", "metalink"].includes(form.elements.type.value)) form.elements.type.value = "file";
    updateType();
    form.elements.url.value = dropped.value;
    form.elements.url.dispatchEvent(new Event("input", { bubbles: true }));
    form.elements.url.focus();
    setMessage(formMessage, `${dropped.kind === "magnet" ? "Magnet" : "Link"} added to the form. Review the download type and destination before adding.`);
  } catch (error) { setMessage(formMessage, error.message, true); }
});

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const authenticated = ["file", "ftps", "ftpes"].includes(form.elements.type.value) && form.elements.authBasic.checked;
  const button = document.getElementById("add-button");
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  setMessage(formMessage, "Adding…");
  try {
    const site = form.elements.type.value === "site";
    const metalink = form.elements.type.value === "metalink";
    const torrent = form.elements.type.value === "torrent";
    const remote = ["ftp", "ftps", "ftpes", "sftp"].includes(form.elements.type.value);
    const limit = Number(form.elements.limitBps.value || 0);
    if (!Number.isSafeInteger(limit) || limit < 0) throw new Error("Speed limit must be a non-negative whole number.");
    const body = {type: form.elements.type.value, url: form.elements.url.value.trim(), category: form.elements.category.value.trim()};
    const notBefore = scheduledTime(form.elements.notBefore.value);
    if (notBefore) body.not_before = notBefore;
    if (site) { body.dir = form.elements.output.value.trim(); body.playlist = form.elements.playlist.checked; body.metadata_only = form.elements.metadataOnly.checked; body.cookies_from_browser = form.elements.cookieBrowser.value; if (!body.metadata_only) { body.format = form.elements.format.value.trim(); body.audio_format = form.elements.audioFormat.value; body.subtitle_lang = form.elements.subtitleLang.value.trim(); body.subtitle_format = form.elements.subtitleFormat.value; body.auto_subtitles = form.elements.autoSubtitles.checked; if (!body.subtitle_lang && (body.subtitle_format || body.auto_subtitles)) throw new Error("Choose a subtitle language before selecting its format or generated captions."); } }
    else if (metalink) { body.dir = form.elements.output.value.trim(); body.parts = Number(form.elements.parts.value); body.bandwidth_limit = limit; body.proxy_url = form.elements.proxyUrl.value.trim(); }
    else if (torrent) {
      body.dir = form.elements.output.value.trim();
      if (torrentPreview) {
        const checked = [...torrentList.querySelectorAll("input[type=checkbox]:checked")].map((input) => input.value);
        Object.assign(body, DexoTorrent.selection(torrentPreview, body.url, checked));
      }
    }
    else if (remote) { body.output = form.elements.output.value.trim(); body.parts = 1; }
    else {
      body.output = form.elements.output.value.trim(); body.parts = Number(form.elements.parts.value); body.sha256 = form.elements.sha256.value.trim(); body.bandwidth_limit = limit; body.proxy_url = form.elements.proxyUrl.value.trim();
    }
    DexoMirrors.apply(body, form.elements.type.value, form.elements.mirrors.value);
    if (authenticated) {
      if (["ftps", "ftpes"].includes(form.elements.type.value)) DexoAuth.validateFTPSURL(body.url, form.elements.type.value);
      else DexoAuth.validateURL(body.url);
      body.secret_ref = await DexoAuth.capture(api, form.elements.authUsername, form.elements.authPassword);
    }
    const job = await api("/v1/jobs", { method: "POST", body });
    setMessage(formMessage, `Added ${job.id}`);
    form.elements.url.value = "";
    form.elements.output.value = "";
    form.elements.sha256.value = "";
    form.elements.mirrors.value = "";
    form.elements.authBasic.checked = false;
    updateAuthFields();
    if (torrent) clearTorrentPreview();
    if (site) {
      form.elements.metadataOnly.checked = false;
      updateType();
      form.elements.format.value = "";
      form.elements.audioFormat.value = "";
      form.elements.subtitleLang.value = "";
      form.elements.subtitleFormat.value = "";
      form.elements.autoSubtitles.checked = false;
      form.elements.cookieBrowser.value = "";
      document.getElementById("format-list").classList.add("hidden");
    }
    await refresh();
  } catch (error) { setMessage(formMessage, authenticated ? "Could not add the protected file. Check the URL, destination, and native vault, then retry." : error.message, true); }
  finally { form.elements.authUsername.value = ""; form.elements.authPassword.value = ""; button.disabled = false; restoreButtonFocus(button, restoreFocus); }
});
document.getElementById("list-formats").addEventListener("click", async () => {
  const button = document.getElementById("list-formats");
  const message = document.getElementById("format-message");
  const list = document.getElementById("format-list");
  const url = form.elements.url.value.trim();
  if (!/^https?:\/\//i.test(url)) return setMessage(message, "Enter a site URL first.", true);
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  list.classList.add("hidden");
  setMessage(message, "Looking up formats…");
  try {
    const browser = form.elements.cookieBrowser.value;
    const result = await api(`/v1/site/formats?url=${encodeURIComponent(url)}${browser ? `&cookies_from_browser=${encodeURIComponent(browser)}` : ""}`);
    list.textContent = result.text || "No formats reported.";
    list.classList.remove("hidden");
    setMessage(message, "Copy one format ID into the field above.");
  } catch (error) { setMessage(message, error.message, true); }
  finally { button.disabled = false; restoreButtonFocus(button, restoreFocus); }
});
form.elements.url.addEventListener("input", () => {
  document.getElementById("format-list").classList.add("hidden");
  setMessage(document.getElementById("format-message"), "");
  if (torrentPreview) clearTorrentPreview();
});
document.getElementById("inspect-torrent").addEventListener("click", async () => {
  const button = document.getElementById("inspect-torrent");
  const source = form.elements.url.value.trim();
  if (!source) { setMessage(torrentMessage, "Enter a magnet link or local .torrent file.", true); return; }
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  clearTorrentPreview();
  setMessage(torrentMessage, source.startsWith("magnet:") ? "Discovering magnet metadata…" : "Inspecting local torrent metadata…");
  try {
    const preview = await api(`/v1/torrent/files?source=${encodeURIComponent(source)}`);
    if (form.elements.type.value !== "torrent" || form.elements.url.value.trim() !== source) throw new Error("Torrent source changed. Inspect its files again.");
    if (!Array.isArray(preview.files) || preview.files.length === 0 || preview.files.length > 4096) throw new Error("Torrent has no selectable files or too many files.");
    torrentPreview = { ...preview, source };
    for (const file of preview.files) {
      const label = document.createElement("label");
      label.className = "check";
      const checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      checkbox.value = file.path;
      checkbox.checked = true;
      label.append(checkbox, document.createTextNode(` ${file.path} (${file.length.toLocaleString()} bytes)`));
      torrentList.append(label);
    }
    document.getElementById("torrent-selection").classList.remove("hidden");
    setMessage(torrentMessage, `${preview.files.length} files. All are selected by default; uncheck files you do not want.`);
  } catch (error) { clearTorrentPreview(); setMessage(torrentMessage, error.message, true); }
  finally { button.disabled = !token || form.elements.type.value !== "torrent"; restoreButtonFocus(button, restoreFocus); }
});
batchForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = document.getElementById("batch-button");
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  batchResults.replaceChildren();
  let urls;
  let queued = 0;
  try {
    urls = DexoBatch.parse(batchForm.elements.urls.value);
    const directory = batchForm.elements.dir.value;
    const parts = Number(batchForm.elements.parts.value);
    const start = Number(batchForm.elements.start.value);
    if (!Number.isInteger(parts) || parts < 1 || parts > 32) throw new Error("Connections must be between 1 and 32.");
    if (!Number.isInteger(start) || start < 1 || start > 999999 || start + urls.length - 1 > 999999) throw new Error("Start number must keep all files within 1 to 999999.");
    const outputs = urls.map((url, index) => DexoBatch.output(directory, start + index, url));
    const notBefore = scheduledTime(batchForm.elements.notBefore.value);
    setMessage(batchMessage, `Queueing 0 of ${urls.length} files…`);
    for (const [index, url] of urls.entries()) {
      const body = { type: "file", url, output: outputs[index], parts, category: batchForm.elements.category.value.trim() };
      if (notBefore) body.not_before = notBefore;
      const job = await api("/v1/jobs", { method: "POST", body });
      queued++;
      batchResults.append(textElement("li", "", `${job.id}: ${url}`));
      setMessage(batchMessage, `Queueing ${queued} of ${urls.length} files…`);
    }
    batchForm.elements.urls.value = "";
    batchForm.elements.start.value = "1";
    setMessage(batchMessage, `Queued all ${queued} file${queued === 1 ? "" : "s"}.`);
    await refresh();
  } catch (error) {
    if (urls && queued) {
      batchForm.elements.urls.value = urls.slice(queued).join("\n");
      batchForm.elements.start.value = String(Number(batchForm.elements.start.value) + queued);
      setMessage(batchMessage, `Queued ${queued} of ${urls.length}. Item ${queued + 1} failed: ${error.message} The remaining ${urls.length - queued} URL(s) are left above for retry.`, true);
      await refresh();
    } else setMessage(batchMessage, error.message, true);
  } finally { button.disabled = false; restoreButtonFocus(button, restoreFocus); }
});
async function loadSettings() {
  const settings = await api("/v1/settings");
  settingsForm.elements.maxConcurrent.value = String(settings.max_concurrent);
  settingsForm.elements.perHost.value = String(settings.per_host);
	settingsForm.elements.globalLimitBps.value = String(settings.global_bandwidth_limit ?? 0);
}
settingsForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = settingsForm.querySelector("button");
  const maxConcurrent = Number(settingsForm.elements.maxConcurrent.value);
  const perHost = Number(settingsForm.elements.perHost.value);
	const globalLimitBps = Number(settingsForm.elements.globalLimitBps.value);
  if (!Number.isInteger(maxConcurrent) || maxConcurrent < 1 || maxConcurrent > 16 || !Number.isInteger(perHost) || perHost < 1 || perHost > maxConcurrent) {
    setMessage(settingsMessage, "Use 1 to 16 simultaneous jobs and no more jobs per host than the global limit.", true);
    return;
  }
	if (!Number.isSafeInteger(globalLimitBps) || globalLimitBps < 0) {
		setMessage(settingsMessage, "Use a non-negative whole number of bytes per second; 0 means unlimited.", true);
		return;
	}
  const restoreFocus = document.activeElement === button;
  button.disabled = true;
  try {
	await api("/v1/settings", { method: "PUT", body: { max_concurrent: maxConcurrent, per_host: perHost, global_bandwidth_limit: globalLimitBps } });
    setMessage(settingsMessage, "Queue limits saved.");
  } catch (error) { setMessage(settingsMessage, error.message, true); }
  finally { button.disabled = false; restoreButtonFocus(button, restoreFocus); }
});
checkUpdateButton.addEventListener("click", async () => {
  const restoreFocus = document.activeElement === checkUpdateButton;
  checkUpdateButton.disabled = true;
  checkedUpdateVersion = "";
  installUpdateButton.classList.add("hidden");
  updateRelease.classList.add("hidden");
  setMessage(updateMessage, "Checking the latest public release…");
  try {
    const result = await api("/v1/update/check");
    switch (result.status) {
      case "update_available":
        checkedUpdateVersion = result.latest_version;
        installUpdateButton.classList.remove("hidden");
        setMessage(updateMessage, `Dexo ${result.latest_version} is available. Installed: ${result.current_version}. Installing will stop the service and return active downloads to the saved queue.`);
        break;
      case "up_to_date": setMessage(updateMessage, `Dexo ${result.current_version} is up to date.`); break;
      case "ahead": setMessage(updateMessage, `Installed Dexo ${result.current_version} is newer than the latest public release ${result.latest_version}.`); break;
      case "unknown": setMessage(updateMessage, `Installed build ${result.current_version} cannot be compared with the latest public release ${result.latest_version}.`); break;
      default: throw new Error("The service returned an invalid update status.");
    }
    const release = new URL(result.release_url);
    if (release.origin === "https://github.com" && release.pathname.startsWith("/GetDexo/dexo/releases/tag/")) {
      updateRelease.href = release.href;
      updateRelease.classList.remove("hidden");
    }
  } catch (error) { setMessage(updateMessage, error.message, true); }
  finally { checkUpdateButton.disabled = !token; restoreButtonFocus(checkUpdateButton, restoreFocus); }
});
installUpdateButton.addEventListener("click", async () => {
  const releaseVersion = checkedUpdateVersion;
  if (!releaseVersion || !window.confirm(`Install Dexo ${releaseVersion}? Dexo will stop, and active downloads will return to the saved queue. After the updater finishes, restart Dexo and inspect the update result file.`)) return;
  installUpdateButton.disabled = true;
  checkUpdateButton.disabled = true;
  setMessage(updateMessage, `Downloading and verifying Dexo ${releaseVersion}… Keep this window open until the updater starts.`);
  try {
    const result = await api("/v1/update/install", { method: "POST", body: { version: releaseVersion } });
    checkedUpdateVersion = "";
    installUpdateButton.classList.add("hidden");
    setMessage(updateMessage, `The verified Dexo ${result.version} updater started. The service will stop and active downloads will stay queued. Check ${result.result_path} for “installed” or an error, then restart Dexo.`);
    updateMessage.tabIndex = -1;
    updateMessage.focus();
  } catch (error) {
    checkedUpdateVersion = "";
    installUpdateButton.classList.add("hidden");
    setMessage(updateMessage, error.message, true);
    checkUpdateButton.disabled = !token;
  }
});
document.getElementById("refresh").addEventListener("click", () => {
  announceQueueRefresh = true;
  refresh();
});
document.getElementById("show-all").addEventListener("change", () => { queuePage = 0; refresh(); });
document.getElementById("category-filter").addEventListener("change", () => { queuePage = 0; refresh(); });
let queueSearchTimer;
queueSearch.addEventListener("input", () => {
  queuePage = 0;
  clearTimeout(queueSearchTimer);
  queueSearchTimer = setTimeout(refresh, 180);
});
queueOlder.addEventListener("click", async () => {
  queuePage++;
  await refresh();
  jobsNode.focus();
});
queueNewer.addEventListener("click", async () => {
  queuePage = Math.max(0, queuePage - 1);
  await refresh();
  jobsNode.focus();
});
async function initialize() {
  if (launchCode) {
    try { token = await DexoBootstrap.exchangeLaunchCode(launchCode); }
    catch (error) { if (!token) setMessage(document.getElementById("auth-message"), error.message, true); }
  }
  setConnected(Boolean(token));
  if (token) {
    refresh();
    loadSettings().catch((error) => setMessage(settingsMessage, error.message, true));
    setInterval(() => { if (!document.hidden) refresh(); }, 3000);
  }
}
initialize();
