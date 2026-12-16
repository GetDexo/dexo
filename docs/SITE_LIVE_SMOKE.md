# Live site adapter smoke

The opt-in smoke checks Dexo against a small public [Wikimedia Commons test video](https://commons.wikimedia.org/wiki/File:Test-webM.webm). It uses a real, separately installed `yt-dlp`; normal CI uses controlled fixtures and does not depend on a third-party website.

From the repository root, with Go and a current `yt-dlp` on `PATH`, run:

```sh
go run ./scripts/site_live_smoke
```

The command builds a disposable `dxo`, checks that port `127.0.0.1:39009` is free, and creates a temporary `DEXO_HOME` and output directories. It tests a metadata-only site command, a direct WebM download, a queued job that fails because the test service cannot find `yt-dlp`, and a retry of that same job after restarting the service with `yt-dlp` on `PATH`. It compares the direct and queued WebM bytes, checks the file header and size, and shuts down the temporary service before removing its files. It refuses to run if another Dexo service already owns the port; stop that service deliberately before retrying. It does not use the default Dexo home, browser profile, or an account.

The fixture is a live external site. A failed run may mean Commons changed or is unavailable, yt-dlp needs an update, or Dexo's adapter regressed. Check the reported step before changing product code. The test is deliberately absent from pull-request and release gates so temporary site failures cannot block unrelated work.

Maintainers can also dispatch the [manual Linux workflow](../.github/workflows/site-live-smoke.yml) from GitHub Actions. It installs a current yt-dlp on a disposable Ubuntu runner, then executes the same smoke; it never changes a developer's local installation.

On 2026-12-16, the smoke passed on macOS arm64 with the official yt-dlp `2026.12.12` binary, whose published SHA-256 checksum was verified. It saved a 15,558-byte WebM through the direct and queued paths and exercised failed-job retry after a missing-tool error. This is one site and one host, not evidence that every site or desktop platform works.
