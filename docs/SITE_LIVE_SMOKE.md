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

To test yt-dlp's distinct `ArchiveOrg` extractor without depending on the Commons fixture, run:

```sh
go run ./scripts/site_live_smoke -archiveorg-only
```

This uses a [public-domain election ad on Internet Archive](https://archive.org/details/Election_Ads/Commercial-Nixon1960ElectionAdToughonDefense.mpg) and selects its small derivative MP4 format. It verifies metadata, a bounded MP4 in a disposable directory, and byte-for-byte equality between direct and queued downloads. The media is deleted after the run and is not redistributed. Add `-archiveorg` to the regular smoke to include this check after Commons, audio, and PeerTube as requested. The independent mode remains useful if another site is temporarily unavailable or rate-limits the runner.

To check a third independent extractor without depending on the other sites, run:

```sh
go run ./scripts/site_live_smoke -youtube-only
```

This uses a [ten-second public YouTube test clip](https://www.youtube.com/watch?v=DTi8wZ1a1TA). It validates `Youtube` metadata and chooses format `160`, a small video-only MP4. Both direct and queued Dexo downloads must produce the same bounded MP4 bytes inside disposable directories. The fixture is downloaded for a temporary compatibility check and is not redistributed. It does not test audio, merging, login, age restrictions, DRM, or other YouTube videos. Because YouTube frequently changes its player, this independent check is opt-in and a failure needs investigation before attributing it to Dexo.

The audio option downloads the same tiny fixture as WAV through both `dxo site` and a queued `dxo add -type site` job. It checks both resulting paths are inside disposable output directories, have a WAV header and a decodable PCM stream according to `ffprobe`, and contain identical bytes. All dependencies are invoked from `PATH`; the smoke does not install them.

The command builds a disposable `dxo`, checks that port `127.0.0.1:39009` is free, and creates a temporary `DEXO_HOME` and output directories. It tests a metadata-only site command, a direct WebM download, a queued job that fails because the test service cannot find `yt-dlp`, and a retry of that same job after restarting the service with `yt-dlp` on `PATH`. It compares the direct and queued WebM bytes, checks the file header and size, and shuts down the temporary service before removing its files. It refuses to run if another Dexo service already owns the port; stop that service deliberately before retrying. It does not use the default Dexo home, browser profile, or an account.

The fixture is a live external site. A failed run may mean Commons changed or is unavailable, yt-dlp needs an update, or Dexo's adapter regressed. Check the reported step before changing product code. The test is deliberately absent from pull-request and release gates so temporary site failures cannot block unrelated work.

Maintainers can also dispatch the [manual Linux and Windows workflow](../.github/workflows/site-live-smoke.yml) from GitHub Actions. It installs a current yt-dlp, Node 24, and FFmpeg on disposable runners, then executes the smoke with `-audio -peertube`; it never changes a developer's local installation. Its independent Archive.org jobs use Node 24 too. The workflow checks that yt-dlp accepts the explicit `--js-runtimes node` option before running those site checks.

The same workflow runs the independent Archive.org check as separate Linux and Windows jobs. The YouTube check is separately opt-in because shared hosted runner IPs can trigger YouTube's bot challenge. To request its Linux, macOS, and Windows jobs, choose the `youtube` checkbox when dispatching the workflow, or run:

```sh
gh workflow run site-live-smoke.yml -R GetDexo/dexo --ref main -f youtube=true
```

When requested, the YouTube jobs install yt-dlp's default dependency group, including matching EJS scripts, on disposable runners. Separate jobs exercise Deno and Node 24. YouTube transfer failures remain failures in the workflow; the opt-in does not suppress them. A Commons or PeerTube outage does not hide the independent Archive.org and YouTube job results.

On 2026-12-16, the smoke passed on macOS arm64 with the official yt-dlp `2026.12.12` binary, whose published SHA-256 checksum was verified. It saved a 15,558-byte WebM through the direct and queued paths and exercised failed-job retry after a missing-tool error. This is one site and one host, not evidence that every site or desktop platform works.

The `-audio` run also passed on 2026-12-16 with FFmpeg `9.1` built in a disposable directory from the [official source archive](https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz). Its detached signature verified against FFmpeg's published release key `FCF986EA15E6E293A5644F10B4322F04D67658D8`; the archive SHA-256 was `1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433`. The fixture contained Vorbis audio, and both Dexo paths produced the same 1,788,238-byte PCM WAV. This validates one format conversion on this host, not every audio format or site.

The [hosted Linux audio run](https://github.com/GetDexo/dexo/actions/runs/49854050055) passed on 2026-12-16 with yt-dlp `2026.12.12` and Ubuntu FFmpeg `8.0.1`. Its direct and queued paths produced the same decodable 1,788,238-byte WAV; the WebM, metadata, missing-tool, and retry checks also passed.

The [hosted Linux and Windows audio run](https://github.com/GetDexo/dexo/actions/runs/49854806631) passed on 2026-12-16 with yt-dlp `2026.12.12`. Both runners produced the same decodable 1,788,238-byte WAV through direct and queued paths, and each verified the 15,558-byte WebM, metadata, missing-tool failure, and retry. The Windows runner used FFmpeg `9.1` from its Chocolatey installation; the Ubuntu runner used FFmpeg `8.0.1`.

On 2026-12-16, the optional PeerTube check passed locally on macOS arm64 with yt-dlp `2026.12.12`. Dexo reported the `PeerTube` extractor for Blender's page; direct and queued 480p MP4 files were identical at 1,548,471 bytes. This is one additional public host, not broad PeerTube compatibility proof.

The [hosted Linux and Windows two-site run](https://github.com/GetDexo/dexo/actions/runs/49860360013) passed on 2026-12-16 after Dexo adopted portable filenames and verified each reported file. Both runners matched the same 1,548,471-byte PeerTube MP4 through direct and queued paths, along with the Wikimedia video, audio, metadata, and retry checks. This covers two specific public fixtures, not every page supported by either extractor.

On 2026-12-17, the independent Archive.org smoke passed locally on macOS arm64 with yt-dlp `2025.10.14`. Its `ArchiveOrg` metadata identified the selected item, and direct and queued format `0` MP4 downloads matched at 4,330,426 bytes. The combined Commons smoke was blocked earlier by Commons HTTP 429 rate limiting in this environment; the Archive.org result does not imply that Commons passed on this date or that other Archive.org items are supported.

The [hosted Linux and Windows Archive.org jobs](https://github.com/GetDexo/dexo/actions/runs/49883947401) also passed with yt-dlp `2026.12.12`, each matching the same 4,330,426-byte direct and queued MP4. The existing Commons and PeerTube jobs passed in that workflow too. This checks one item per extractor and does not establish broad site compatibility.

On 2026-12-17, the independent YouTube smoke passed locally on macOS arm64 with the official yt-dlp `2026.12.12` binary (published SHA-256 verified). Its `Youtube` metadata identified the ten-second test clip; direct and queued format `160` MP4 files matched at 26,022 bytes. This is one specific public video and a video-only format, not broad YouTube support.

The first [hosted YouTube matrix](https://github.com/GetDexo/dexo/actions/runs/49923802928) failed on an overly strict smoke assertion: the hosted yt-dlp metadata had the correct `Youtube` ID and title, while the decoded duration was zero. After removing that assertion, the [rerun](https://github.com/GetDexo/dexo/actions/runs/49924359147) reached direct media, where shared runner IPs faced YouTube's bot challenge. A [2026-12-17 matrix](https://github.com/GetDexo/dexo/actions/runs/49972629342) again passed the independent Commons, PeerTube, and Archive.org jobs but failed the optional YouTube jobs on Linux, macOS, and Windows: yt-dlp reported an HTTP 429 or a sign-in challenge and warned that no supported JavaScript runtime was installed. These failures do not prove the Dexo adapter fails on an ordinary user's machine; the earlier local pass does not prove general YouTube compatibility. For YouTube, yt-dlp now [recommends Deno and EJS solver scripts](https://github.com/yt-dlp/yt-dlp/wiki/EJS), and its [FAQ explains the 429 and cookie cases](https://github.com/yt-dlp/yt-dlp/wiki/FAQ#http-error-429-too-many-requests-or-402-payment-required). Do not treat a shared runner challenge as a passing YouTube test.

The [dependency-complete rerun](https://github.com/GetDexo/dexo/actions/runs/49974238371) installed Deno and matching yt-dlp EJS scripts on all three hosted systems. All independent Commons, PeerTube, and Archive.org jobs passed; YouTube still returned the sign-in bot challenge on Linux, macOS, and Windows. The earlier missing-runtime warning did not recur, which isolates the remaining hosted failure to site access rather than that dependency.

The [v0.2.27 Node-backed public-site matrix](https://github.com/GetDexo/dexo/actions/runs/49990545642) passed Commons, PeerTube, audio, retry, and independent Archive.org checks on hosted Linux and Windows. Both YouTube modes were intentionally skipped in this run. It demonstrates the installed Node runtime path for those three public fixtures, not YouTube access or broad site compatibility.
