const assert = require("node:assert/strict");
const test = require("node:test");
const { apply, available } = require("./mirrors.js");

test("file submission keeps mirror order and ignores blank lines", () => {
  const body = { type: "file", url: "https://primary.example/file" };
  assert.equal(apply(body, "file", " https://one.example/file \r\n\nhttps://two.example/file\nhttps://one.example/file\n"), body);
  assert.deepEqual(body.mirrors, [
    "https://one.example/file",
    "https://two.example/file",
    "https://one.example/file",
  ]);
  assert.deepEqual(apply({ type: "file" }, "file", "  \n\r\n"), { type: "file" });
});

test("file submission accepts eight mirrors and rejects nine before adding them", () => {
  const eight = Array.from({ length: 8 }, (_, i) => `https://mirror${i}.example/file`).join("\n");
  const body = { type: "file" };
  apply(body, "file", eight);
  assert.equal(body.mirrors.length, 8);
  const rejected = { type: "file" };
  assert.throws(() => apply(rejected, "file", `${eight}\nhttps://ninth.example/file`), /no more than 8 mirror URLs/);
  assert.equal(rejected.mirrors, undefined);
});

test("mirror URLs are omitted for every non-file form type", () => {
  const tooMany = "https://mirror.example/file\n".repeat(9);
  for (const type of ["site", "metalink", "torrent", "ftp", "sftp"]) {
    const body = { type };
    assert.equal(apply(body, type, tooMany), body);
    assert.equal(body.mirrors, undefined, type);
  }
});

test("mirror field is available only for connected file jobs", () => {
  assert.equal(available("file", true), true);
  assert.equal(available("file", false), false);
  assert.equal(available("file", null), false);
  for (const type of ["site", "metalink", "torrent", "ftp", "sftp"]) {
    assert.equal(available(type, true), false, type);
  }
});
