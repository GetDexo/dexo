const assert = require("node:assert/strict");
const test = require("node:test");
const { filter, inspectDetails } = require("./queue.js");

const jobs = [
  { id: "a1", output: "/Downloads/Report.pdf", url: "https://example.com/report", category: "Work", state: "completed", type: "file" },
  { id: "b2", output: "/Downloads/song.mp3", url: "https://media.example/song", category: "", state: "running", type: "site" },
  { id: "c3", output: "/Downloads/archive.zip", url: "https://example.org/archive", category: "Work", state: "paused", type: "file" },
];

test("finds jobs by filename, URL, ID, state, and type without changing order", () => {
  for (const [query, expected] of [
    ["REPORT", ["a1"]], ["media.example", ["b2"]], ["C3", ["c3"]],
    ["running", ["b2"]], ["file", ["a1", "c3"]],
  ]) {
    assert.deepEqual(filter(jobs, "", query).map(job => job.id), expected);
  }
  assert.deepEqual(filter(jobs, "", "  "), jobs);
});

test("combines search with category and uncategorized filters", () => {
  assert.deepEqual(filter(jobs, "category:Work", "example.com").map(job => job.id), ["a1"]);
  assert.deepEqual(filter(jobs, "uncategorized", "SONG").map(job => job.id), ["b2"]);
  assert.deepEqual(filter(jobs, "uncategorized", "report"), []);
});

test("inspect details show the speed cap and exact torrent selection", () => {
  assert.deepEqual(inspectDetails({ bandwidth_limit: 2048, selected_files: ["album/track 1.flac", "album/cover.jpg"] }), [
    ["Speed limit", `${(2048).toLocaleString()} bytes/s`],
    ["Selected torrent file", "album/track 1.flac"],
    ["Selected torrent file", "album/cover.jpg"],
  ]);
  assert.deepEqual(inspectDetails({ bandwidth_limit: 0 }), []);
});
