const DexoMirrors = (() => {
  const limit = 8;

  function available(type, connected) {
    return Boolean(connected) && type === "file";
  }

  function apply(body, type, text) {
    if (type !== "file") return body;
    const mirrors = text.split(/\r?\n/).map((url) => url.trim()).filter(Boolean);
    if (mirrors.length > limit) throw new Error(`Enter no more than ${limit} mirror URLs.`);
    if (mirrors.length) body.mirrors = mirrors;
    return body;
  }

  return { available, apply };
})();

if (typeof module !== "undefined") module.exports = DexoMirrors;
