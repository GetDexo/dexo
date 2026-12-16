# Dexo's local Rain fork

This directory starts from `github.com/cenkalti/rain/v2` tag `v2.2.1`. Its original MIT `LICENSE` is retained. Dexo's root `go.mod` resolves Rain to this directory so the compiled binaries use this source.

Dexo added a stopped-torrent `ConfigureSelection` hook, a private scratch storage wrapper for unselected file bytes that share a wanted v1 piece, wanted-piece filtering in peer and webseed pickers, selected-only completion notification, and selected-piece progress. Existing nil-selection behavior remains Rain's full-torrent path. Changes are confined to `torrent/selection_storage.go`, `torrent/session_torrent.go`, `torrent/torrent.go`, `torrent/torrent_allocation.go`, `torrent/torrent_pieces.go`, `internal/piecepicker/piecepicker.go`, and `internal/piecepicker/webseed.go`, plus `internal/piecepicker/selection_test.go`.

The Dexo API does not yet expose file selection. `internal/torrentadapter` uses the fork only when its experimental `SelectedFiles` config is supplied directly; normal queued torrent jobs pass nil and still download all files. The local fork and its license are available in Dexo's source repository. Binary archives include Rain's MIT notice in `third_party/LICENSE.rain` and `third_party/NOTICES.md`.
