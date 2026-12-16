# Selective BitTorrent files: implementation plan

**Status: engine planning stage only.** `internal/torrentselect` now validates a torrent file layout and computes the pieces required by a fixed file selection, including shared boundary pieces. It is not connected to Rain or the Dexo API. Dexo still downloads every file in a torrent. Do not expose a file selector until the engine can avoid downloading unneeded pieces, report selected progress accurately, and resume the same selection.

## Why the current Rain adapter cannot do this

Dexo pins Rain v2.2.1. Its public `Torrent.Files()` returns `File` values with `Path()` and `Length()` only. `AddTorrentOptions` has no wanted-file field, and `Torrent` has no file-priority or selection method. Rain's `piecepicker.New` receives every piece, `allocator.Run` opens every file, `checkCompletion` waits for the entire bitfield, and `Stats.Bytes.Total` is the entire torrent length. Filtering `completedFiles()` in Dexo would merely hide downloaded files; it would not save network or disk use. `Config.CustomStorage` cannot be implemented outside Rain's module because its interface uses `internal/storage` types.

[Rain public API](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/session_torrent.go), [add options](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/session_add.go), [piece picker](https://github.com/cenkalti/rain/blob/v2.2.1/internal/piecepicker/piecepicker.go), [completion](https://github.com/cenkalti/rain/blob/v2.2.1/torrent/torrent_pieces.go), [allocator](https://github.com/cenkalti/rain/blob/v2.2.1/internal/allocator/allocator.go).

## Recommended engine change

Fork the pinned MIT-licensed Rain version under a Dexo-controlled module, retain its copyright/license notices, and make a focused, tested file-selection patch. Keep full-torrent behavior as the empty-selection default. Avoid an unpinned upgrade or replacing the engine at the same time. [Anacrolix/torrent](https://github.com/anacrolix/torrent) has public file priorities, but its current branch requires Go 1.26.12 and carries an MPL-2.0 license, so it is not a drop-in replacement for the present Go 1.23 and Rain MIT dependency set.

1. Add immutable `WantedFiles []string` to Rain's add options and persist it in the resume database. Use exact torrent-relative paths from metainfo, not output paths or glob patterns. Reject duplicates, missing paths, empty selections, and selection changes against an existing resume database. A nil/empty field retains the existing all-files behavior. For magnets, hold the option until metadata arrives, then validate before allocation or any data-piece request.
2. Derive a wanted-piece bitmap from the byte ranges of selected files. Include a piece that overlaps even one selected byte; BitTorrent v1 hashes require the entire piece, so adjacent unselected bytes inside that piece are unavoidable. Modify peer and webseed picking, endgame logic, and allowed-fast picking to honor the bitmap. Stop when all wanted pieces are verified, even if the global bitfield is incomplete. Do not mark the torrent as a complete seed or announce it as one.
3. Keep the full piece-to-file map for hashing. Route unselected file bytes that share a wanted piece to a private scratch area inside the job state directory, and never create user-visible unselected files. Preserve safe canonical paths and reject traversal, absolute paths, symlink escapes, and case-fold collisions before opening output files. Remove scratch data on cancel and after successful completion; retain what is required for pause/resume.
4. Expose selected bytes and verified selected bytes separately from Rain's all-torrent statistics. Dexo's `bytes_done` and `total_bytes` must refer to the selected file set; the returned `files` list must contain only selected outputs. Keep the selected path list in Dexo's persisted `Job` and pass it to every resumed adapter run. Failed selection validation should fail the job clearly without writing outside its job directory.
5. Add metadata discovery before selection. Local `.torrent` files can be parsed without network access. Magnets need a bounded, cancelable metadata-only inspection operation that does not start payload allocation/download; cache the exact metainfo or info hash used when enqueueing so the preview and job cannot disagree. Return stable path, length, and index values for UI/CLI selection.

## Dexo integration after the engine patch

- Add `selected_files` to the torrent create request and persisted `Job`, and `-file PATH` (repeatable) to `dxo add -type torrent`. `dxo torrent files SOURCE` should list metadata paths. Preserve `dxo add -type torrent -dir DIR SOURCE` as the full-torrent default. Reject `-file` for other job types and unknown paths before queueing when metadata is available.
- Add the same file list and checkboxes to the local UI, with an explicit **All files** default. A magnet can show an **Inspecting files** state while metadata arrives; require an explicit user selection before enqueueing a subset. The UI and CLI must submit the same `selected_files` API field.
- For local `.torrent` files, snapshot metainfo before parsing and queueing. For magnets, bind selection to the discovered info hash/metainfo. Revalidate selection in the worker before any payload download; preview results are not a security boundary.
- Update `docs/TORRENT.md`, API/CLI help, and bundled release docs only after the feature passes the tests below.

## Required tests before exposing the feature

- Unit tests for path canonicalization, duplicates, missing/empty selections, case collisions, unsafe paths, and piece ranges where selected and unselected files share a piece.
- Rain fork tests for peer and webseed pickers, selected-only completion, selected progress, and restart with the same or a changed selection.
- Local seeder integration test with at least three files, selecting the middle one: selected file has exact bytes; other visible files are absent; network bytes are bounded to wanted pieces and protocol overhead. Pause/resume and cancel must preserve or clean scratch/resume data correctly.
- API, CLI, and UI tests proving identical selection semantics and full-torrent default.

Until those tests pass, Dexo should reject a `selected_files` field instead of silently downloading everything.
