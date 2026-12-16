# BitTorrent jobs

Dexo accepts a `magnet:` link containing a v1 `btih` hash or a local `.torrent` file. The API payload is:

```json
{"type":"torrent","url":"magnet:?xt=urn:btih:...","dir":"/downloads"}
```

For a local file, set `url` to its path. Dexo copies its metainfo into the state directory before enqueueing, so the original can be moved later. Each job stores resume data in `<state>/torrent/<job-id>.db` and writes files in `<dir>/<job-id>/<torrent-name>/`. The job's `files`, `bytes_done` and `total_bytes` fields use the same API as other downloads. `bytes_done` counts pieces verified by Rain. Pause retains data and resume state. Cancel removes the job's torrent data and resume database. Completed jobs stop downloading and do not continue seeding.

Torrent sessions use an ephemeral DHT port so concurrent jobs do not fight over a fixed port. Magnet metadata discovery still depends on reachable peers or trackers. Dexo currently supports BitTorrent v1 hashes, all files in a torrent, and local `.torrent` files. It does not support selective file download, torrent creation, v2-only magnet hashes, seeding after completion, or remote `.torrent` URLs. The [selective-file implementation plan](TORRENT_SELECTION.md) explains the required engine and product changes. Downloads of copyrighted material must be authorized by the user.

The adapter uses a [local fork of Rain v2.2.1](../third_party/rain/DEXO_CHANGES.md), based on the latest Rain release compatible with the module's Go 1.23 target. Its experimental selection engine is not exposed by Dexo's queue, CLI, or UI. Rain is MIT licensed; its notice is in [`third_party/LICENSE.rain`](../third_party/LICENSE.rain). Other transitive Go modules and their exact versions are recorded in `go.mod` and `go.sum`; bundled notices are in [`third_party/NOTICES.md`](../third_party/NOTICES.md).
