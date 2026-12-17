# BitTorrent jobs

Dexo accepts a `magnet:` link containing a v1 `btih` hash or a local `.torrent` file. The API payload is:

```json
{"type":"torrent","url":"magnet:?xt=urn:btih:...","dir":"/downloads"}
```

For a local file, set `url` to its path. Dexo copies its metainfo into the state directory before enqueueing, so the original can be moved later. Each job stores resume data in `<state>/torrent/<job-id>.db` and writes files in `<dir>/<job-id>/<torrent-name>/`. The job's `files`, `bytes_done` and `total_bytes` fields use the same API as other downloads. `bytes_done` counts pieces verified by Rain. Pause retains data and resume state. Cancel removes the job's torrent data and resume database. Completed jobs stop downloading and do not continue seeding.

### Upgrading an unfinished torrent job

New jobs record a private ownership marker while downloading. Dexo checks it
before resuming or removing `<dir>/<job-id>`, then removes it when the job
completes. Jobs created before this marker existed cannot prove that their
output directory has not been replaced. Their resume fails safely and cancel
leaves existing output in place.

Current source adds an explicit recovery path for a paused or failed legacy
job. First inspect the job and note its exact output directory. Choose a
different, existing destination parent with enough free space for a complete
copy of the old partial data:

```sh
dxo inspect JOB_ID
dxo recover -legacy-root /old/downloads/JOB_ID -to /new/downloads JOB_ID
dxo resume JOB_ID
```

The recovery command copies the old directory to `/new/downloads/JOB_ID`,
leaves the original files untouched, and updates the saved job only after the
copy succeeds. On resume, Dexo hashes the copied torrent pieces before
starting network downloads; missing or corrupt pieces are fetched again. It
rejects an existing destination directory and symlinks in the old output.
The desktop UI offers the same action after a legacy ownership failure. The
public v0.2.31 release does not yet include this recovery command. With that
version, cancel and remove the old job, then add the torrent or magnet again;
the new job downloads into a new directory while the old partial data remains.

To download a subset of a local `.torrent` or magnet link, inspect its paths and select one or more exact names:

```sh
dxo torrent files ./release.torrent
dxo add -type torrent -dir ./downloads -file 'bundle/part-2.bin' ./release.torrent
dxo torrent files 'magnet:?xt=urn:btih:...'
dxo add -type torrent -dir ./downloads -file 'bundle/part-2.bin' 'magnet:?xt=urn:btih:...'
```

The local UI has an **Inspect torrent files** button and starts with all files checked. Uncheck unwanted files before adding the job. CLI and UI both send `selected_files` and the preview `info_hash`; Dexo compares the hash with its saved metainfo snapshot and rejects a changed file. The API preview is `GET /v1/torrent/files?source=<local-path-or-magnet>` and requires the normal service bearer token. Magnet preview contacts peers or trackers for metadata only, waits at most 25 seconds through the API, and limits metadata to 10 MiB. It returns a short-lived `metadata_id` for queueing the exact snapshot. A selected local-file create request looks like:

```json
{"type":"torrent","url":"/path/release.torrent","dir":"/downloads","selected_files":["bundle/part-2.bin"],"info_hash":"0123456789abcdef0123456789abcdef01234567"}
```

For a magnet, use the magnet URL in `url` and include `metadata_id` from its preview. The preview expires after 30 minutes and is consumed by a successful queue request; inspect again to retry later. Dexo checks that the saved metainfo hash matches both the preview and magnet URL before queuing. The selected job uses that saved metainfo across restarts. Normal magnet jobs without `selected_files` continue to download all files.

Selected progress counts verified bytes in chosen files. Pieces shared with adjacent files may transfer extra bytes for hash verification, but unselected files remain outside the visible output folder. The selected paths and total are persisted with the job and replayed on restart. Omitting `selected_files` retains the original all-files behavior; an empty list is rejected.

Torrent sessions use an ephemeral DHT port so concurrent jobs do not fight over a fixed port. Magnet metadata discovery still depends on reachable peers or trackers. Dexo currently supports BitTorrent v1 hashes and local `.torrent` files. It does not support torrent creation, v2-only magnet hashes, seeding after completion, or remote `.torrent` URLs. The [selective-file implementation notes](TORRENT_SELECTION.md) describe the engine and platform limits. Downloads of copyrighted material must be authorized by the user.

The adapter's local integration test exercises [BEP 15 UDP tracker](https://www.bittorrent.org/beps/bep_0015.html) discovery from a magnet link through a real peer and checks the downloaded bytes. It does not establish reachability or availability of public trackers and peers. On resume, Dexo also checks that the saved torrent's info hash still matches the source magnet, so a changed source cannot silently continue another swarm.

The adapter uses a [local fork of Rain v2.2.1](../third_party/rain/DEXO_CHANGES.md), based on the latest Rain release compatible with the module's Go 1.23 target. Rain is MIT licensed; its notice is in [`third_party/LICENSE.rain`](../third_party/LICENSE.rain). Other transitive Go modules and their exact versions are recorded in `go.mod` and `go.sum`; bundled notices are in [`third_party/NOTICES.md`](../third_party/NOTICES.md).
