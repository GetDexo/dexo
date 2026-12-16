const assert = require("node:assert/strict");
const test = require("node:test");
const { selection } = require("./torrent.js");

const preview = { source: "/tmp/a.torrent", info_hash: "a".repeat(40), files: [{ path: "bundle/first.bin" }, { path: "bundle/middle.bin" }] };

test("torrent UI defaults to all files and binds a subset to preview hash", () => {
  assert.deepEqual(selection(null, preview.source, []), {});
  assert.deepEqual(selection(preview, preview.source, ["bundle/first.bin", "bundle/middle.bin"]), { selected_files: ["bundle/first.bin", "bundle/middle.bin"], info_hash: preview.info_hash });
  assert.deepEqual(selection(preview, preview.source, ["bundle/middle.bin"]), { selected_files: ["bundle/middle.bin"], info_hash: preview.info_hash });
});

test("torrent UI rejects empty, unknown, duplicate, and stale selections", () => {
  assert.throws(() => selection(preview, preview.source, []), /Select at least one/);
  assert.throws(() => selection(preview, preview.source, ["bundle/unknown.bin"]), /invalid/);
  assert.throws(() => selection(preview, preview.source, ["bundle/first.bin", "bundle/first.bin"]), /invalid/);
  assert.throws(() => selection(preview, "/tmp/changed.torrent", ["bundle/first.bin"]), /source changed/);
});

test("torrent UI binds magnet selection to discovered metadata", () => {
  const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567";
  const discovered = { ...preview, source: magnet, metadata_id: "abcdef123456" };
  assert.deepEqual(selection(discovered, magnet, ["bundle/middle.bin"]), {
    selected_files: ["bundle/middle.bin"], info_hash: preview.info_hash, metadata_id: "abcdef123456",
  });
  assert.throws(() => selection({ ...discovered, metadata_id: "" }, magnet, ["bundle/middle.bin"]), /expired/);
});
