# Live site adapter smoke

The opt-in smoke checks Dexo against a small public [Wikimedia Commons test video](https://commons.wikimedia.org/wiki/File:Test-webM.webm). It uses a real, separately installed `yt-dlp`; normal CI uses controlled fixtures and does not depend on a third-party website.

From the repository root, with Go and a current `yt-dlp` on `PATH`, run:

```sh
go run ./scripts/site_live_smoke
```

To include real audio extraction, place `ffmpeg` and `ffprobe` on `PATH` as well and run:

```sh
go run ./scripts/site_live_smoke -audio
```

To check a second extractor, add `-peertube` (with or without `-audio`):

```sh
go run ./scripts/site_live_smoke -peertube
```

This also checks metadata, a direct download, and a queued download for a small [Blender PeerTube clip](https://video.blender.org/w/4f9qYWd4X5gE1Ffr2knZGL). It selects the 480p MP4 format, verifies a bounded MP4 file inside each disposable output directory, and compares the two files byte for byte. The clip is publicly accessible on Blender's own site; its yt-dlp metadata reports the license as unknown, so this smoke downloads it only for a temporary compatibility check and does not redistribute it.

The audio option downloads the same tiny fixture as WAV through both `dxo site` and a queued `dxo add -type site` job. It checks both resulting paths are inside disposable output directories, have a WAV header and a decodable PCM stream according to `ffprobe`, and contain identical bytes. All dependencies are invoked from `PATH`; the smoke does not install them.

The command builds a disposable `dxo`, checks that port `127.0.0.1:39009` is free, and creates a temporary `DEXO_HOME` and output directories. It tests a metadata-only site command, a direct WebM download, a queued job that fails because the test service cannot find `yt-dlp`, and a retry of that same job after restarting the service with `yt-dlp` on `PATH`. It compares the direct and queued WebM bytes, checks the file header and size, and shuts down the temporary service before removing its files. It refuses to run if another Dexo service already owns the port; stop that service deliberately before retrying. It does not use the default Dexo home, browser profile, or an account.

The fixture is a live external site. A failed run may mean Commons changed or is unavailable, yt-dlp needs an update, or Dexo's adapter regressed. Check the reported step before changing product code. The test is deliberately absent from pull-request and release gates so temporary site failures cannot block unrelated work.

Maintainers can also dispatch the [manual Linux and Windows workflow](../.github/workflows/site-live-smoke.yml) from GitHub Actions. It installs a current yt-dlp and FFmpeg on disposable runners, then executes the smoke with `-audio -peertube`; it never changes a developer's local installation.

On 2026-12-16, the smoke passed on macOS arm64 with the official yt-dlp `2026.12.12` binary, whose published SHA-256 checksum was verified. It saved a 15,558-byte WebM through the direct and queued paths and exercised failed-job retry after a missing-tool error. This is one site and one host, not evidence that every site or desktop platform works.

The `-audio` run also passed on 2026-12-16 with FFmpeg `9.1` built in a disposable directory from the [official source archive](https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz). Its detached signature verified against FFmpeg's published release key `FCF986EA15E6E293A5644F10B4322F04D67658D8`; the archive SHA-256 was `1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433`. The fixture contained Vorbis audio, and both Dexo paths produced the same 1,788,238-byte PCM WAV. This validates one format conversion on this host, not every audio format or site.

The [hosted Linux audio run](https://github.com/GetDexo/dexo/actions/runs/49854050055) passed on 2026-12-16 with yt-dlp `2026.12.12` and Ubuntu FFmpeg `8.0.1`. Its direct and queued paths produced the same decodable 1,788,238-byte WAV; the WebM, metadata, missing-tool, and retry checks also passed.

The [hosted Linux and Windows audio run](https://github.com/GetDexo/dexo/actions/runs/49854806631) passed on 2026-12-16 with yt-dlp `2026.12.12`. Both runners produced the same decodable 1,788,238-byte WAV through direct and queued paths, and each verified the 15,558-byte WebM, metadata, missing-tool failure, and retry. The Windows runner used FFmpeg `9.1` from its Chocolatey installation; the Ubuntu runner used FFmpeg `8.0.1`.

On 2026-12-16, the optional PeerTube check passed locally on macOS arm64 with yt-dlp `2026.12.12`. Dexo reported the `PeerTube` extractor for Blender's page; direct and queued 480p MP4 files were identical at 1,548,471 bytes. This is one additional public host, not broad PeerTube compatibility proof.

The [hosted Linux and Windows two-site run](https://github.com/GetDexo/dexo/actions/runs/49860360013) passed on 2026-12-16 after Dexo adopted portable filenames and verified each reported file. Both runners matched the same 1,548,471-byte PeerTube MP4 through direct and queued paths, along with the Wikimedia video, audio, metadata, and retry checks. This covers two specific public fixtures, not every page supported by either extractor.
