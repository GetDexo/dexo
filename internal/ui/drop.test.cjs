const assert = require("node:assert/strict");
const test = require("node:test");
const { urls } = require("./drop.js");

function transfer(uriList, plain = "", files = []) {
  return { files, getData(type) { return type === "text/uri-list" ? uriList : plain; } };
}

test("single dragged link uses uri-list and preserves its URL", () => {
  assert.deepEqual(urls(transfer("# source\r\nhttps://example.com/archive.zip?part=1\r\n", "Not a URL")),
    { kind: "file", value: "https://example.com/archive.zip?part=1" });
  assert.deepEqual(urls(transfer("", " https://example.com/a ")), { kind: "file", value: "https://example.com/a" });
});

test("multiple links move together to bounded batch input", () => {
  assert.deepEqual(urls(transfer("# links\r\nhttps://a.example/one\r\nhttp://b.example/two\r\n")), {
    kind: "batch", value: "https://a.example/one\nhttp://b.example/two", count: 2,
  });
  assert.throws(() => urls(transfer("https://a.example/one\nftp://b.example/two")), /Line 2/);
  assert.throws(() => urls(transfer("https://a.example/one\nmagnet:?xt=urn:btih:abc")), /Line 2/);
});

test("magnet links select torrent, while unsafe or unusable drops are rejected", () => {
  assert.deepEqual(urls(transfer("magnet:?xt=urn:btih:abc")), { kind: "magnet", value: "magnet:?xt=urn:btih:abc" });
  assert.throws(() => urls(transfer("magnet:?dn=missing-hash")), /torrent identifier/);
  assert.throws(() => urls(transfer("https://user:pass@example.com/file")), /plain HTTP or HTTPS/);
  assert.throws(() => urls(transfer("", "", [{}])), /local file/);
  assert.throws(() => urls(transfer("javascript:alert(1)")), /plain HTTP or HTTPS/);
});
