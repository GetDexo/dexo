const assert = require("node:assert/strict");
const test = require("node:test");
const { parse, output } = require("./batch.js");

test("batch parser keeps ordered duplicates and ignores only full-line comments", () => {
  assert.deepEqual(parse("\ufeff # links\r\n\r\n https://example.com/a#part \nhttp://example.org/b\nhttps://example.com/a#part\n"), [
    "https://example.com/a#part", "http://example.org/b", "https://example.com/a#part",
  ]);
});

test("batch validation reports line and rejects the full invalid list", () => {
  assert.throws(() => parse("https://valid.example/a\nftp://invalid.example/b"), /Line 2: expected a plain HTTP or HTTPS URL/);
  assert.throws(() => parse("https://valid.example/a\nhttps://user:pass@example.com/b"), /Line 2: expected a plain HTTP or HTTPS URL/);
  assert.throws(() => parse("https://example.com/a b"), /Line 1: URL contains whitespace/);
  assert.throws(() => parse("# only comments\n"), /contains no URLs/);
  assert.throws(() => parse(`https://example.com/${"a".repeat(4096)}`), /Line 1 exceeds 4096 bytes/);
  assert.throws(() => parse("https://example.com/a\n".repeat(1001)), /more than 1000 URLs/);
});

test("batch paths are numbered, sanitized, and use folder separator", () => {
  assert.equal(output("/Users/me/Downloads", 1, "https://example.com/archive.zip"), "/Users/me/Downloads/0001-archive.zip");
  assert.equal(output("C:\\Downloads\\", 2, "https://example.com/a%3Ab.zip"), "C:\\Downloads\\0002-a_b.zip");
  assert.equal(output("/tmp/", 3, "https://example.com/"), "/tmp/0003-download");
  assert.equal(output("/tmp", 4, "https://example.com/subdir/"), "/tmp/0004-subdir");
  assert.throws(() => output("\n", 1, "https://example.com/a"), /output folder/);
});
