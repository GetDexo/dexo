# Selective BitTorrent files: implementation plan

**Status: experimental engine stage only.** `internal/torrentselect` validates a torrent file layout and computes the pieces required by a fixed file selection, including shared boundary pieces. The local Rain fork and `internal/torrentadapter.Config.SelectedFiles` now use that plan for local `.torrent` files in direct adapter calls. Dexo's queue/API/CLI/UI still pass nil and download every file. Do not expose a selector until metadata preview, selected-byte progress, and atomic path safety are complete.

## Why upstream Rain cannot do this directly

Dexo pins Rain v2.2.1. Its public `Torrent.Files()` returns `File` values with `Path()` and `Length()` only. `AddTorrentOptions` has no wanted-file field, and `Torrent` has no file-priority or selection method. Rain's `piecepicker.New` receives every piece, `allocator.Run` opens every file, `checkCompletion` waits for the entire bitfield, and `Stats.Bytes.Total` is the entire torrent length. Filtering `completedFiles()` in Dexo would merely hide downloaded files; it would not save network or disk use. `Config.CustomStorage` cannot be implemented outside Rain's module because its interface uses `internal/storage` types.

[Rain public API](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/session_torrent.go), [add options](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/session_add.go), [piece picker](https://github.com/cenkalti/rain/blob/v2.2.1/internal/piecepicker/piecepicker.go), [completion](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/torrent_pieces.go), [allocator](https://github.com/cenkalti/rain/blob/v2.2.1/internal/allocator/allocator.go).

## Engine stage

The pinned MIT-licensed Rain version is now forked locally under `third_party/rain` with its original `LICENSE` and a [change record](../third_party/rain/DEXO_CHANGES.md). Full-torrent behavior remains the nil-selection default. [Anacrolix/torrent](https://github.com/anacrolix/torrent) has public file priorities, but its current branch requires Go 1.26.12 and carries an MPL-2.0 license, so it is not a drop-in replacement for the present Go 1.23 and Rain MIT dependency set.

- **Implemented, hidden:** exact local `.torrent` file paths are validated by `internal/torrentselect`; nil means all files and an explicit empty list fails. The adapter stores the selected path list and info hash in a private state manifest and rejects a changed selection or missing selection state on restart.
- **Implemented, hidden:** the fork filters peer and webseed requests to wanted pieces, including whole pieces shared with adjacent unselected files. It keeps the full piece map for verification, writes unselected neighboring bytes to private scratch storage, and gives selected jobs a completion channel separate from Rain's full-torrent completion announcement. Scratch survives pause and is removed after success or cancel.
- **Still required:** selected progress currently counts verified *wanted pieces*, including neighboring bytes. Before API/UI exposure, derive verified selected-file bytes from those pieces so `bytes_done` and `total_bytes` refer to selected file lengths. The queue's persisted `Job` also needs the exact selected paths so a resume reuses them.
- **Still required:** the selected output wrapper rejects existing symlinks but checks the path before Rain opens it; a local writer could swap a path between those operations. Replace this with atomic no-follow path opening on each supported OS, or another storage mechanism that cannot leave the job root. Verify file and directory collisions across platforms.
- **Still required:** local `.torrent` metadata preview and a bounded metadata-only magnet inspection flow. Selection currently rejects magnets. Bind a preview to the exact metainfo or info hash queued for download.

## Dexo integration after the engine patch

- Add `selected_files` to the torrent create request and persisted `Job`, and `-file PATH` (repeatable) to `dxo add -type torrent`. `dxo torrent files SOURCE` should list metadata paths. Preserve `dxo add -type torrent -dir DIR SOURCE` as the full-torrent default. Reject `-file` for other job types and unknown paths before queueing when metadata is available.
- Add the same file list and checkboxes to the local UI, with an explicit **All files** default. A magnet can show an **Inspecting files** state while metadata arrives; require an explicit user selection before enqueueing a subset. The UI and CLI must submit the same `selected_files` API field.
- For local `.torrent` files, snapshot metainfo before parsing and queueing. For magnets, bind selection to the discovered info hash/metainfo. Revalidate selection in the worker before any payload download; preview results are not a security boundary.
- Update `docs/TORRENT.md`, API/CLI help, and bundled release docs only after the feature passes the tests below.

## Required tests before exposing the feature

- Unit tests for path canonicalization, duplicates, missing/empty selections, case collisions, unsafe paths, and piece ranges where selected and unselected files share a piece.
- Rain fork tests for peer and webseed pickers, selected-only completion, selected progress, and restart with the same or a changed selection. The local adapter tests now cover the peer path, selected-only completion and restart; add more direct picker and state-transition tests before exposure.
- Local seeder integration test with at least three files, selecting the middle one: selected file has exact bytes; other visible files are absent; network bytes are bounded to wanted pieces and protocol overhead. These cases, pause/resume, and cancel cleanup are now covered in the adapter's local seeder tests. Repeat on Windows and Linux release targets before exposure.
- API, CLI, and UI tests proving identical selection semantics and full-torrent default.

Until those tests pass, Dexo should reject a `selected_files` field instead of silently downloading everything.
