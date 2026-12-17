# Dexo

Dexo is a free, open-source cross-platform download manager built in Go and licensed under [Apache-2.0](LICENSE). The `dxo` CLI and desktop UI control the same local job service. Browser extensions submit jobs to that service. Development is supported by optional donations; no download features are paywalled.

## Download

The latest public release is [Dexo v0.2.34](https://github.com/GetDexo/dexo/releases/tag/v0.2.34), with GoReleaser-built portable archives for Windows, macOS, and Linux on amd64 and arm64, Linux `.deb` and `.rpm` packages, a Windows installer and local Chocolatey package, plus unsigned Chrome, Edge, and Firefox development packages. Verify downloads against the release checksum manifests, then follow the [installation guide](docs/INSTALL.md) or [download page](https://getdexo.net/download/). The macOS and Windows builds are currently unsigned; browser extensions are still awaiting store publication.

Windows users can use the pinned [Scoop manifest](packaging/scoop/README.md) for a verified CLI and desktop shortcut installation.
macOS and Linux users can install through the [Dexo Homebrew tap](packaging/homebrew/README.md), which verifies the public release archive before installation.
The [shell installer](site/install.sh) provides a checksum-verifying per-user install on macOS and Linux. Debian/Ubuntu and Fedora users can install the release packages through `apt` and `dnf` from local downloads. The [Chocolatey local package](packaging/chocolatey/README.md) has passed Windows install and removal checks. WinGet catalog submission depends on [Windows signing and install verification](docs/WINDOWS_SIGNING.md).

## Build and run

Requires Go 1.23 or newer. CI uses Go 1.27.5; use that version to reproduce CI builds, especially on current macOS releases.

```sh
go build -o dxo ./cmd/dxo
./dxo add https://example.com/archive.zip  # unique filename in Downloads
./dxo add -o ./archive.zip -parts 4 https://example.com/archive.zip
./dxo add -type site -dir ./downloads 'https://example.com/watch?v=123'
./dxo add -type metalink -dir ./downloads https://example.com/release.meta4
./dxo add -type ftp -o ./archive.zip ftp://example.com/pub/archive.zip
./dxo add -type ftps -o ./archive.zip -auth-ftps ftps://example.com/pub/archive.zip
./dxo add -type ftpes -o ./archive.zip -auth-ftps ftpes://example.com/pub/archive.zip
./dxo update check
./dxo add -type sftp -o ./archive.zip sftp://user@example.com/var/pub/archive.zip
./dxo add -type torrent -dir ./downloads 'magnet:?xt=urn:btih:…'
./dxo add -type torrent -dir ./downloads ./release.torrent
./dxo torrent files ./release.torrent
./dxo add -type torrent -dir ./downloads -file 'bundle/part-2.bin' ./release.torrent
./dxo add -type file -o ./archive.zip -proxy http://proxy.example:8080 https://example.com/archive.zip
./dxo add -type file -o ./private.zip -auth-basic https://example.com/private.zip
./dxo add -type file -o ./archive.zip -sha256 HEX_DIGEST -mirror https://mirror.example.com/archive.zip https://example.com/archive.zip
./dxo add -type file -o ./archive.zip -category Work -not-before 2026-12-17T09:00:00+05:30 https://example.com/archive.zip
./dxo batch -dir ./downloads urls.txt
./dxo formats 'https://example.com/watch?v=123'
./dxo add -type site -format 18 -dir ./downloads 'https://example.com/watch?v=123'
./dxo add -type site -audio-format mp3 -dir ./downloads 'https://example.com/watch?v=123'
./dxo add -type site -subtitle-lang en -subtitle-format srt -dir ./downloads 'https://example.com/watch?v=123'
./dxo add -type site -metadata-only -dir ./downloads 'https://example.com/watch?v=123'
./dxo ps
./dxo inspect JOB_ID
./dxo watch JOB_ID
./dxo pause JOB_ID
./dxo resume JOB_ID
./dxo recover -legacy-root /old/downloads/JOB_ID -to /new/downloads JOB_ID
./dxo retry FAILED_JOB_ID
./dxo cancel JOB_ID
./dxo rm JOB_ID
./dxo ps -a -json
./dxo settings
./dxo settings -max-concurrent 4 -per-host 2
./dxo settings -global-limit-bps 1048576
./dxo ui
./dxo shutdown
```

The first job command starts the local service automatically. Run `./dxo serve` if you prefer to keep it in the foreground. `./dxo shutdown` stops an existing service and saves active jobs back to the queue for the next start. Jobs are stored in your user config directory under `dexo/jobs.json`; set `DEXO_HOME` to use a different directory. It listens only on `127.0.0.1:39009` and requires a private bearer token saved in the same directory. Only one service instance can bind that address.

Unfinished torrents from versions before v0.2.32 may lack output ownership markers and fail safely on resume. For a paused or failed legacy job, inspect its old output parent with `dxo inspect JOB_ID`, then run `dxo recover -legacy-root /old/downloads/JOB_ID -to /new/downloads JOB_ID` with the exact old job directory and a different existing destination parent. Dexo copies the partial files into a new private job directory and leaves the original untouched. This needs enough free space for a full copy. Run `dxo resume JOB_ID` afterward: Rain hashes the copied pieces before downloading, so corrupt or missing pieces are fetched again. The UI offers the same recovery action on a legacy ownership failure. A destination with an existing same-named directory is rejected.

The queue runs up to four jobs at once by default, with up to two per source host; both limits are saved and adjustable through `dxo settings` or the UI. `dxo settings -global-limit-bps N` caps aggregate HTTP file and Metalink traffic across concurrent jobs; zero removes that cap. Queued and running jobs survive a service restart. Use `-not-before` with an RFC3339 timestamp to schedule a start within the next 365 days; use `-category` to label jobs for the UI filter. Both options also work with `dxo batch`. `pause` and `cancel` stop network work and keep the job record; `retry` queues a failed job again. `dxo rm JOB_ID` removes a finished job from history while keeping downloaded files. HTTP downloads with validated ranges keep completed parts and reuse them on resume after checking the remote resource and local part hashes. Servers without safe ranges restart from zero. The UI at `dxo ui` uses the same queue and controls. The optional [`dexo-desktop` launcher](docs/DESKTOP.md) opens it in a browser app-style window when supported. `dxo ps` and the UI show live progress when the source reports a size. `dxo watch JOB_ID` prints state and progress changes until a job finishes, and exits with an error if the job fails.

For a one-shot download without the service:

```sh
./dxo get -o ./archive.zip -parts 4 https://example.com/archive.zip
```

The HTTP engine validates byte-range responses and joins parallel parts when the server provides a strong validator; otherwise it uses one connection. It retries bounded transient HTTP failures and never overwrites an existing destination. Set `-sha256 HEX` on `add` or `get` (or use the UI field) to verify the complete file before it appears at the destination. A queued file job can have up to eight additional HTTP(S) mirrors via repeatable `-mirror URL` flags or the UI. With an expected SHA-256 and compatible range servers, Dexo can fetch distinct parts concurrently from multiple mirrors and checks the whole file before publication. Otherwise, it tries sources in order as complete-file fallbacks with separate resumable partials. Set `-limit-bps N` to cap the aggregate bytes per second of an HTTP or Metalink job. Set `-proxy URL` for an HTTP or HTTPS proxy on a file or Metalink job (or `get`); see [PROXY.md](docs/PROXY.md).

Use `-auth-basic` or the UI's Basic authentication fields for protected HTTPS files. Dexo prompts in the terminal or captures the fields in its local UI, stores credentials in the operating system vault, and saves only an opaque reference with the job. See [CREDENTIALS.md](docs/CREDENTIALS.md).

Site downloads use an optional installed [yt-dlp](https://github.com/yt-dlp/yt-dlp) executable. They use the same queue and job controls, with live progress for the current media item. For a one-shot site download without the queue:

```sh
./dxo site -dir ./downloads 'https://example.com/watch?v=123'
```

Use `-audio-format best` for the original audio or `-audio-format mp3` (also `m4a`, `opus`, `flac`, and other supported formats) to extract audio. Audio extraction requires FFmpeg and ffprobe. `-subtitle-lang en` downloads a subtitle sidecar when available; add `-auto-subs` to include generated captions for that language. `-subtitle-format srt` requests a preferred subtitle format. `-metadata-only` saves a private `.info.json` file in the output directory without downloading media; it cannot be combined with format, audio, or subtitle options. The direct `dxo site -metadata-only -dir ./downloads URL` command does the same outside the queue. Some site formats require FFmpeg. yt-dlp can change as websites change, and supported sites can temporarily break.

For a site that needs your own signed-in session, explicitly select a browser: `dxo add -type site -cookies-from-browser firefox -dir ./downloads URL` or use **Signed-in browser** in the UI. yt-dlp reads current cookies from that browser when the job runs; Dexo stores only the browser name. The default does not access browser cookies. See [site formats and authenticated access](docs/SITE_FORMATS.md).

Maintainers can run the [opt-in live site smoke](docs/SITE_LIVE_SMOKE.md) with a real yt-dlp installation to check both direct and queued site jobs against a small public Commons video.

Anonymous FTP and SSH-agent SFTP downloads also use the shared queue. FTP is unencrypted and lacks a strong content hash, so Dexo rejects embedded credentials and resumes only after checking server metadata and saved partial data. SFTP requires a loaded SSH agent and a trusted `known_hosts` entry; Dexo does not store keys or passwords. See [FTP.md](docs/FTP.md) and [SFTP.md](docs/SFTP.md). Site format discovery and selection are described in [SITE_FORMATS.md](docs/SITE_FORMATS.md).

## Verify

```sh
go test ./...
go vet ./...
```

See the [product and engineering plan](docs/PLAN.md) for browser integrations and the protocol roadmap.

Portable build and browser setup instructions are in [INSTALL.md](docs/INSTALL.md) and [BROWSER.md](docs/BROWSER.md). Read the [privacy note](PRIVACY.md) before use. Contributions are welcome under [CONTRIBUTING.md](CONTRIBUTING.md); report security issues through [SECURITY.md](SECURITY.md).
