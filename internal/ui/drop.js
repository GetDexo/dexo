// Interpret browser link drags without submitting a job or changing form state.
const DexoDrop = (() => {
  const batch = typeof module === "undefined" ? DexoBatch : require("./batch.js");
  function urls(dataTransfer) {
    if (dataTransfer.files?.length) throw new Error("Drop a link, not a local file. Enter a .torrent path in the Torrent form.");
    const uriList = dataTransfer.getData("text/uri-list");
    const plain = dataTransfer.getData("text/plain");
    const text = uriList || plain;
    if (!text) throw new Error("Drop an HTTP, HTTPS, or magnet link.");
    if (new TextEncoder().encode(text).length > (1 << 20)) throw new Error("Dropped link text exceeds 1 MiB.");
    const lines = text.split(/\r?\n/u).map(line => line.trim()).filter(line => line && !(uriList && line.startsWith("#")));
    if (!lines.length) throw new Error("Drop an HTTP, HTTPS, or magnet link.");
    if (lines.length === 1 && /^magnet:/iu.test(lines[0])) {
      if (new TextEncoder().encode(lines[0]).length > 4096) throw new Error("Magnet link exceeds 4,096 bytes.");
      if (/\s/u.test(lines[0])) throw new Error("Magnet link contains whitespace.");
      let magnet;
      try { magnet = new URL(lines[0]); } catch { throw new Error("Invalid magnet link."); }
      if (magnet.protocol !== "magnet:" || !magnet.searchParams.get("xt")) throw new Error("Magnet link needs a torrent identifier.");
      return { kind: "magnet", value: lines[0] };
    }
    const parsed = batch.parse(lines.join("\n"));
    return parsed.length === 1 ? { kind: "file", value: parsed[0] } : { kind: "batch", value: parsed.join("\n"), count: parsed.length };
  }

  return { urls };
})();

if (typeof module !== "undefined") module.exports = DexoDrop;
