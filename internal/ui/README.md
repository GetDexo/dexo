# Local UI integration

Mount `ui.Handler()` at `/ui` and `/ui/` on the same loopback `http.ServeMux` as the authenticated `/v1/jobs` API. For example:

```go
mux := http.NewServeMux()
mux.Handle("/ui", ui.Handler())
mux.Handle("/ui/", ui.Handler())
mux.Handle("/v1/ui/", uibootstrap.New(token, "http://127.0.0.1:39009").Handler())
mux.Handle("/v1/", manager.Handler(m, token))
```

The CLI requests a short-lived, one-time launch code with its private service token, then opens `http://127.0.0.1:39009/ui/#code=CODE`. The page removes the fragment immediately and exchanges the code from the same origin for the service token. It keeps the token in browser session storage for reloads and uses it as a bearer token on same-origin API calls. The static HTML, CSS, and JS contain no token or job data.

The page follows Dexo's website design tokens. Its theme defaults to the browser's color scheme and an explicit light or dark choice is kept in local storage under `dexo-theme`. The self-hosted Manrope, Newsreader, and JetBrains Mono font files and their OFL licenses are bundled in `fonts/`; the page does not request fonts from a third party.

The **Check for updates** button calls the authenticated local `/v1/update/check` endpoint only when clicked. It uses the same public-release comparison as `dxo update check`, displays the installed and latest versions, and links to the verified GitHub release page. The rendered browser smoke uses a controlled endpoint response to verify the button, release link, and keyboard focus without depending on GitHub availability; the endpoint has separate Go tests. For a helper-managed installation, **Install verified update** requires a separate confirmation, rechecks the requested latest version, verifies the release archive, then starts the external installer and stops the service. The updater waits for service exit before replacing installed files. Active jobs remain in the queue; restart Dexo and inspect the reported result file after the update. Homebrew and Scoop users should update through their package managers. The opt-in [process-level smoke](../../scripts/release/ui_update_install_smoke.py) checks the HTTP handoff, receipt, token, active-job recovery, and scheduled-job preservation in a disposable installation.

The UI supports adding direct HTTP(S) files, bounded batches of HTTP(S) files, Metalink manifests, and yt-dlp site jobs. It shows active and finished jobs, details, and pause, resume, and cancel controls. HTTP jobs show received bytes and a progress bar when the server provides a total size. An optional expected SHA-256 digest verifies a complete HTTP file before it is published.

Drag an HTTP(S) link onto **New download** to fill its URL field, or a magnet link to select Torrent and fill the source. Dropping multiple HTTP(S) links moves them into **Add multiple files**, preserving existing batch URLs when the combined list is valid. A drop never submits a job; review the download type, destination, and any existing form settings before clicking Add. Local file drops are rejected because browsers do not expose a trustworthy local torrent path to this page.

The queue renders 100 jobs per page. After **Older jobs** or **Newer jobs**, keyboard focus moves to the download-jobs region, whose accessible description announces the current page and job count. Tab continues into that page's job controls. Background progress polling keeps focus on the current control.

For a site job, **List available formats** asks yt-dlp for the current page's format table through the authenticated local service. Enter one format ID to request that format, or leave the field blank for yt-dlp's default. **Audio only** requests the best audio source and optionally converts it to MP3, M4A, Opus, FLAC, or WAV using FFmpeg and ffprobe. Dexo checks for both tools before starting an audio job and reports missing commands in the job detail; `dxo doctor` checks the same installation. An explicit format ID overrides the audio source choice. Format lists depend on the site and may change. Dexo does not load yt-dlp configuration files. Browser cookies are read only when the user explicitly selects **Signed-in browser**, and the selection also applies to format discovery; the job database stores the browser name, never cookie values. Playlists remain off unless explicitly selected.

Enter one literal **Subtitle language** tag, such as `en` or `pt-BR`, to save a separate subtitle file when available. A preferred `srt`, `vtt`, or `ass` format can be requested. **Include generated captions** opts into yt-dlp's automatic subtitles for that same language. Both settings require a language; the job detail shows them after submission. Subtitle files are saved alongside the media, while the job's completed file list reports media paths only.

**Save metadata JSON only** requests a site report instead of media. It works with the explicit playlist switch; media, audio, subtitle, and format controls hide while selected. Dexo saves a new private `.info.json` file under the selected output folder, and the completed job links that file as its result. The report can contain URLs and site metadata; review it before sharing.

Running site jobs report the current media item's received and total bytes when yt-dlp provides them. The queue refreshes this progress every few seconds. In a playlist, the bar resets for each item; it is not the percentage of the whole playlist.

The queue displays up to 100 job cards per page. **Find jobs** searches the full loaded queue by job ID, output name, source link, category, type, or state before pagination; it combines with the category and finished-job filters. The result count is announced to assistive technology, and a search with no matches shows an explicit empty state.

Batch input uses one URL per line, ignores blanks and full-line `#` comments, and validates the full list before making any API calls. The limits are 1,000 URLs, 1 MiB of text, and 4,096 bytes per line. The UI submits ordinary file jobs to the same API as the single-download form and CLI. It generates numbered names in the chosen existing output folder. If the service rejects an item after earlier jobs were queued, the UI reports the queued count and job IDs, leaves only the unsubmitted URLs in the form, and advances **Start number** so a retry keeps its original numbered paths. The browser cannot inspect the destination folder before submission, so an existing file can cause such a partial failure. Refresh the queue to see the submitted jobs.
