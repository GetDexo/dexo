// Browser-side validation mirrors the CLI batch format before any API request.
const DexoBatch = (() => {
  const MAX_BYTES = 1 << 20;
  const MAX_LINE_BYTES = 4096;
  const MAX_URLS = 1000;
  const encoder = new TextEncoder();

  function parse(text) {
    if (encoder.encode(text).length > MAX_BYTES) throw new Error(`Batch input exceeds ${MAX_BYTES} bytes.`);
    const urls = [];
    for (const [index, raw] of text.split("\n").entries()) {
      const line = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
      if (encoder.encode(line).length > MAX_LINE_BYTES) throw new Error(`Line ${index + 1} exceeds ${MAX_LINE_BYTES} bytes.`);
      const value = (index === 0 ? line.replace(/^\ufeff/, "") : line).trim();
      if (!value || value.startsWith("#")) continue;
      if (urls.length >= MAX_URLS) throw new Error(`Line ${index + 1}: more than ${MAX_URLS} URLs.`);
      if (/\s/u.test(value)) throw new Error(`Line ${index + 1}: URL contains whitespace.`);
      let url;
      try { url = new URL(value); }
      catch { throw new Error(`Line ${index + 1}: invalid URL.`); }
      if (!["http:", "https:"].includes(url.protocol) || !url.hostname || url.username || url.password) {
        throw new Error(`Line ${index + 1}: expected a plain HTTP or HTTPS URL.`);
      }
      urls.push(value);
    }
    if (!urls.length) throw new Error("Batch input contains no URLs.");
    return urls;
  }

  function output(folder, index, raw) {
    const directory = folder.trim();
    if (!directory || /[\r\n\0]/u.test(directory)) throw new Error("Enter a valid output folder.");
    const url = new URL(raw);
    const encoded = url.pathname.replace(/\/+$/, "").split("/").pop() || "";
    let base;
    try { base = decodeURIComponent(encoded); }
    catch { base = encoded; }
    base = base.replace(/[\p{Cc}<>:"/\\|?*]/gu, "_").replace(/^[ .]+|[ .]+$/g, "");
    if (!base) base = "download";
    base = Array.from(base).slice(0, 120).join("");
    const separator = directory.includes("\\") && !directory.includes("/") ? "\\" : "/";
    return `${directory}${/[\\/]$/.test(directory) ? "" : separator}${String(index).padStart(4, "0")}-${base}`;
  }

  return { parse, output };
})();

if (typeof module !== "undefined") module.exports = DexoBatch;
