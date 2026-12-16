const assert = require("node:assert/strict");
const fs = require("node:fs");
const test = require("node:test");
const { validateURL, validateFTPSURL, capture } = require("./auth.js");

test("authenticated file URLs require HTTPS without userinfo or fragments", () => {
  validateURL("https://example.com/file?download=1");
  for (const raw of ["http://example.com/file", "https://user:pass@example.com/file", "https://example.com/file#part", "not a URL"]) {
    assert.throws(() => validateURL(raw));
  }
});

test("authenticated FTPS URLs reject embedded credentials and URL extras", () => {
  validateFTPSURL("ftps://example.com/file");
  validateFTPSURL("ftpes://example.com/file");
  assert.throws(() => validateFTPSURL("ftps://example.com/file", "ftpes"));
  for (const raw of ["ftp://example.com/file", "ftps://user:pass@example.com/file", "ftpes://user:pass@example.com/file", "ftps://example.com/file?token=x", "ftpes://example.com/file#part", "not a URL"]) {
    assert.throws(() => validateFTPSURL(raw));
  }
  const script = fs.readFileSync(require.resolve("./app.js"), "utf8");
  assert.match(script, /DexoAuth\.validateFTPSURL\(body\.url, form\.elements\.type\.value\)/);
  assert.match(script, /\["file", "ftps", "ftpes"\]\.includes\(form\.elements\.type\.value\)/);
});

test("capture clears both fields before network use and returns only an opaque reference", async () => {
  const username = { value: "alice" };
  const password = { value: "private-password" };
  const ref = `dexo-secret:v1:${"a".repeat(43)}`;
  const result = await capture(async (path, options) => {
    assert.equal(path, "/v1/ui/credentials/basic");
    assert.equal(username.value, "");
    assert.equal(password.value, "");
    assert.equal(options.body.username, "alice");
    assert.equal(options.body.password, "private-password");
    return { secret_ref: ref };
  }, username, password);
  assert.equal(result, ref);
});

test("capture clears fields on rejection and UI uses a generic protected-file error", async () => {
  const username = { value: "alice" };
  const password = { value: "private-password" };
  await assert.rejects(capture(async () => { throw new Error("remote echoed private-password"); }, username, password));
  assert.equal(username.value, "");
  assert.equal(password.value, "");
  const script = fs.readFileSync(require.resolve("./app.js"), "utf8");
  assert.match(script, /authenticated \? "Could not add the protected file\./);
  assert.match(script, /finally \{ form\.elements\.authUsername\.value = ""; form\.elements\.authPassword\.value = ""/);
});
