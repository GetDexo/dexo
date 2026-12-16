(function (root) {
  function selection(preview, source, selectedPaths) {
    if (!preview) return {};
    if (preview.source !== source) throw new Error("Torrent source changed. Inspect its files again.");
    if (!Array.isArray(preview.files) || preview.files.length === 0 || !preview.info_hash) throw new Error("Torrent preview is invalid. Inspect its files again.");
    const available = new Set(preview.files.map((file) => file.path));
    if (available.size !== preview.files.length) throw new Error("Torrent preview contains duplicate file paths.");
    if (selectedPaths.length === 0) throw new Error("Select at least one torrent file.");
    if (new Set(selectedPaths).size !== selectedPaths.length || selectedPaths.some((path) => !available.has(path))) throw new Error("Torrent selection is invalid. Inspect its files again.");
    const result = { selected_files: selectedPaths, info_hash: preview.info_hash };
    if (source.startsWith("magnet:")) {
      if (!/^[0-9a-f]{12}$/.test(preview.metadata_id || "")) throw new Error("Magnet preview has expired. Inspect its files again.");
      result.metadata_id = preview.metadata_id;
    }
    return result;
  }
  const api = { selection };
  if (typeof module !== "undefined") module.exports = api;
  root.DexoTorrent = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
