const tokenFromLink = new URLSearchParams(location.hash.slice(1)).get("token");
if (tokenFromLink) {
  sessionStorage.setItem("dexoToken", tokenFromLink);
  history.replaceState(null, "", location.pathname + location.search);
}
let token = sessionStorage.getItem("dexoToken");
const jobsNode = document.getElementById("jobs");
const listMessage = document.getElementById("list-message");
const formMessage = document.getElementById("form-message");
const form = document.getElementById("add-form");

function setMessage(node, text, error = false) {
  node.textContent = text;
  node.classList.toggle("error", error);
}

function setConnected(connected) {
  document.getElementById("auth-message").classList.toggle("hidden", connected);
  form.querySelectorAll("input, button").forEach((element) => { element.disabled = !connected; });
  document.getElementById("refresh").disabled = !connected;
}

async function api(path, options = {}) {
  const response = await fetch(path, {
    method: options.method || "GET",
    headers: { Authorization: `Bearer ${token}`, ...(options.body ? { "Content-Type": "application/json" } : {}) },
    body: options.body ? JSON.stringify(options.body) : undefined,
    credentials: "omit",
    cache: "no-store",
  });
  if (response.status === 401) {
    sessionStorage.removeItem("dexoToken");
    token = null;
    setConnected(false);
    throw new Error("Connection expired. Open this page again with dxo ui.");
  }
  if (!response.ok) throw new Error((await response.text()).trim() || `Request failed (${response.status})`);
  return response.json();
}

function textElement(tag, className, value) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.textContent = value;
  return node;
}

function actionButton(label, action, id, dangerous = false) {
  const button = textElement("button", dangerous ? "danger" : "", label);
  button.type = "button";
  button.addEventListener("click", async () => {
    button.disabled = true;
    try {
      await api(`/v1/jobs/${encodeURIComponent(id)}/${action}`, { method: "POST" });
      setMessage(listMessage, `${{ pause: "Paused", resume: "Resumed", cancel: "Canceled" }[action]} job ${id}.`);
      await refresh();
    } catch (error) {
      setMessage(listMessage, error.message, true);
    } finally { button.disabled = false; }
  });
  return button;
}

function jobCard(job) {
  const row = textElement("article", "job", "");
  const content = document.createElement("div");
  const title = textElement("div", "job-title", "");
  const filename = job.output.split(/[\\/]/).pop() || job.output;
  title.append(textElement("strong", "", filename));
  title.append(textElement("span", `badge ${job.state}`, job.state));
  content.append(title);
  const meta = textElement("p", "job-meta", "");
  for (const value of [job.id, job.output, job.url]) meta.append(textElement("span", "", value));
  content.append(meta);
  const details = document.createElement("details");
  details.className = "job-details";
  details.append(textElement("summary", "", "Details"));
  const lines = textElement("div", "", "");
  for (const [label, value] of [
    ["Connections", String(job.parts)],
    ["Added", new Date(job.created_at).toLocaleString()],
    ["Updated", new Date(job.updated_at).toLocaleString()],
  ]) lines.append(textElement("p", "", `${label}: ${value}`));
  details.append(lines);
  content.append(details);
  if (job.error) content.append(textElement("p", "job-error", job.error));
  const actions = textElement("div", "job-actions", "");
  if (["queued", "running"].includes(job.state)) actions.append(actionButton("Pause", "pause", job.id));
  if (["paused", "failed"].includes(job.state)) actions.append(actionButton("Resume", "resume", job.id));
  if (["queued", "running", "paused"].includes(job.state)) actions.append(actionButton("Cancel", "cancel", job.id, true));
  row.append(content, actions);
  return row;
}

async function refresh() {
  if (!token) return;
  try {
    const all = document.getElementById("show-all").checked;
    const jobs = await api(`/v1/jobs${all ? "?all=true" : ""}`);
    jobsNode.replaceChildren(...jobs.map(jobCard));
    if (!jobs.length) jobsNode.append(textElement("div", "empty", "No downloads yet. Add one above."));
    if (!listMessage.classList.contains("error")) setMessage(listMessage, `${jobs.length} job${jobs.length === 1 ? "" : "s"}`);
  } catch (error) { setMessage(listMessage, error.message, true); }
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  const button = document.getElementById("add-button");
  button.disabled = true;
  setMessage(formMessage, "Adding…");
  try {
    const job = await api("/v1/jobs", { method: "POST", body: {
      url: form.elements.url.value.trim(),
      output: form.elements.output.value.trim(),
      parts: Number(form.elements.parts.value),
    }});
    setMessage(formMessage, `Added ${job.id}`);
    form.elements.url.value = "";
    form.elements.output.value = "";
    await refresh();
  } catch (error) { setMessage(formMessage, error.message, true); }
  finally { button.disabled = false; }
});
document.getElementById("refresh").addEventListener("click", refresh);
document.getElementById("show-all").addEventListener("change", refresh);
setConnected(Boolean(token));
if (token) {
  refresh();
  setInterval(() => { if (!document.hidden && !jobsNode.contains(document.activeElement)) refresh(); }, 3000);
}
