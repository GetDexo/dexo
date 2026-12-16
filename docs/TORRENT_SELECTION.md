# Selective BitTorrent files: implementation plan

**Status: local `.torrent` and magnet selection are wired into the queue, authenticated API, CLI, and local UI.** `internal/torrentselect` validates the file layout and computes the pieces required by exact selected paths, including shared boundary pieces. The manager snapshots metainfo, verifies its info hash against the preview, and persists the selected paths so restart uses the same plan. Omitting a selection keeps the original full-torrent behavior.

## Why upstream Rain cannot do this directly

Dexo pins Rain v2.2.1. Its public `Torrent.Files()` returns `File` values with `Path()` and `Length()` only. `AddTorrentOptions` has no wanted-file field, and `Torrent` has no file-priority or selection method. Rain's `piecepicker.New` receives every piece, `allocator.Run` opens every file, `checkCompletion` waits for the entire bitfield, and `Stats.Bytes.Total` is the entire torrent length. Filtering `completedFiles()` in Dexo would merely hide downloaded files; it would not save network or disk use. `Config.CustomStorage` cannot be implemented outside Rain's module because its interface uses `internal/storage` types.

[Rain public API](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/session_torrent.go), [add options](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/session_add.go), [piece picker](https://github.com/cenkalti/rain/blob/v2.2.1/internal/piecepicker/piecepicker.go), [completion](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/torrent_pieces.go), [allocator](https://github.com/cenkalti/rain/blob/v2.2.1/internal/allocator/allocator.go).

## Engine stage

The pinned MIT-licensed Rain version is now forked locally under `third_party/rain` with its original `LICENSE` and a [change record](../third_party/rain/DEXO_CHANGES.md). Full-torrent behavior remains the nil-selection default. [Anacrolix/torrent](https://github.com/anacrolix/torrent) has public file priorities, but its current branch requires Go 1.26.12 and carries an MPL-2.0 license, so it is not a drop-in replacement for the present Go 1.23 and Rain MIT dependency set.

- Exact local `.torrent` file paths are validated by `internal/torrentselect`; nil means all files and an explicit empty list fails. The adapter stores the selected path list and info hash in a private state manifest and rejects a changed selection or missing selection state on restart. The manager persists the same paths in the job record.
- The fork filters peer and webseed requests to wanted pieces, including whole pieces shared with adjacent unselected files. It keeps the full piece map for verification, writes unselected neighboring bytes to private scratch storage, and gives selected jobs a completion channel separate from Rain's full-torrent completion announcement. Scratch survives pause and is removed after success or cancel.
- `SelectionProgress` counts selected-file bytes covered by verified pieces, excluding neighboring unselected bytes. `torrentadapter.PreviewLocal` parses a nonempty regular `.torrent` file of at most 10 MiB with Rain's metainfo parser and validates the resulting paths offline. It reports the info hash, piece length, and file sizes.
- On Linux and macOS, selected jobs get an exclusively created private output directory. Selected file storage walks from a held directory descriptor with `openat`, `O_NOFOLLOW`, and private directory checks. Symlinks at the selected root, parent, or leaf are rejected. Existing output roots on first run are rejected; resume requires a real private directory.
- On local Windows drives, selected file and scratch opens use `NtCreateFile` relative to held directory handles, disallow reparse traversal, inspect each opened handle, and keep rename/delete sharing disabled while descendants are opened or payload bytes are written. [Windows CI run 49775430065](https://github.com/GetDexo/dexo/actions/runs/49775430065) passed root, parent, and intermediate-ancestor junction tests, plus selected download/resume. UNC and device paths fail closed until separately tested.
- Magnet inspection uses Rain's `StopAfterMetadata` mode in a temporary session. The API bounds discovery to 25 seconds and Rain rejects metadata over 10 MiB. A private short-lived preview snapshot supplies exact metainfo to the selected job; the queue checks both the preview hash and magnet `btih`, then persists the snapshot for restart. An uninspected magnet still downloads all files.

## Product integration

- `selected_files` is in the torrent create request and persisted `Job`. `-file PATH` is repeatable in `dxo add -type torrent`; `dxo torrent files SOURCE` lists metadata paths. `dxo add -type torrent -dir DIR SOURCE` still downloads all files.
- The local UI offers file checkboxes after an explicit preview. All files start checked. An inspected selection uses the same `selected_files` and `info_hash` fields as the CLI. No selected files is rejected.
- Local metainfo is snapshotted before parsing and queueing, and the preview hash is compared with the snapshot. The worker validates the selected plan before payload download. For magnets, `metadata_id` ties the preview to saved metadata; selecting files requires a current preview.

## Verification

- Unit tests for path canonicalization, duplicates, missing/empty selections, case collisions, unsafe paths, and piece ranges where selected and unselected files share a piece.
- Rain fork tests cover wanted peer and webseed pickers and safe selected file opens. Local adapter tests cover selected-only completion, selected-byte progress, pause/resume, changed-selection rejection, and cancel cleanup.
- Local seeder integration tests use three files and select the middle one: selected bytes match exactly, neighboring visible files are absent, and payload transfer is bounded to wanted pieces. The manager test restarts a queued selection before its real transfer; adapter tests cover pause/resume and cancel cleanup. Windows CI runs selected adapter tests.
- Manager, API, CLI, and UI tests cover the same selection semantics and full-torrent default. A manager end-to-end test restarts a queued selected job and downloads only the chosen middle file from a local seeder.

The current scope excludes Windows UNC/device-root selected outputs and BitTorrent v2-only magnets.
