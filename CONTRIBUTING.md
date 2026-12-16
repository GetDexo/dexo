# Contributing to Dexo

Dexo is free and open source under [Apache-2.0](LICENSE). Contributions to the repository are offered under that license unless a file states otherwise.

Before a larger change, open an issue describing the user problem and proposed behavior. Small fixes can go directly to a pull request. Keep the CLI, local API, UI, and browser handoff consistent: one job should have the same state and controls in every interface.

## Local checks

Use Go 1.27.5 to reproduce CI builds. The module declares Go 1.23 as its minimum, but older Go linkers can fail on current macOS releases. Before opening a pull request, run:

```sh
go test ./...
go vet ./...
go build ./cmd/dxo
```

If you change the UI or extensions, also check JavaScript syntax with `node --check` and test the affected browser manually. If you change download behavior, add a test that exercises a server response or state transition that could fail in practice.

Keep credentials, cookies, local API tokens, and real download data out of commits and test fixtures. Site extraction uses an optional external yt-dlp installation; review third-party licenses before adding bundled dependencies.

Report security issues privately using [SECURITY.md](SECURITY.md).
