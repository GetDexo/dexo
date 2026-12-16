# Dexo download manager plan

## Product direction

Build one private, dependable download manager for Windows, macOS, and Linux on common x64 and ARM64 systems. Its CLI and desktop UI are two controls for the same installed product, engine, job database, settings, and license. A download added in either interface appears in both. Browser extensions, OS share actions, and an optional local automation API are additional ways to submit jobs. Mobile operating systems, every CPU architecture, and every browser are later compatibility targets, not a launch promise.

IDM is a useful usability reference: it advertises segmented transfers, resume, scheduling, categories, and browser integration. aria2 is a useful engine reference: it supports HTTP(S), FTP, SFTP, BitTorrent, Metalink, multiple sources for one file, checksums, session recovery, and RPC control. The product should combine approachable controls with a capable, scriptable engine. Do not promise a fixed speed multiplier: acceleration depends on the server and network. [IDM features](https://www.internetdownloadmanager.com/features2.html), [aria2 features](https://aria2.github.io/manual/en/html/README.html)

## Name

The product name is Dexo, the CLI is `dxo`, the GitHub organization is `GetDexo`, and the domain is `getdexo.net`.

## Architecture

```text
CLI ────────────────────────────────────────┐
Desktop UI ─────────────────────────────────┤
Browser extensions ── native host/bridge ───┼── local job service ── job store
OS share action / drag and drop ────────────┤          │
Optional automation client ─────────────────┘          ▼
                                             scheduler + transfer adapters
                                                │       │        │
                                             HTTP(S)  FTP/SFTP  Metalink/Torrent
                                                │
                                         site extractor adapter
                                                        │
                                          temporary data + verified final files
```

The installed app starts the local job service on demand or at login. Both UI and CLI connect to it; a portable CLI mode can run the same Go engine directly for one-off downloads without a service. The CLI must not have a separate queue or different feature behavior. Use one versioned job API for `add`, `list`, `inspect`, `pause`, `resume`, `cancel`, `retry`, and settings. The native messaging host should be a small bridge to this API, not a second download engine. Keep it restricted to approved extension IDs. Prefer a local Unix socket or named pipe; if a loopback API is offered, require authentication and narrow origin rules. The browser should send a URL and the user's explicit action; cookies, authorization headers, and page data need separate opt-in handling and narrow storage rules.

Model a job as a destination, one or more sources, policy, state, and verification data. The scheduler owns fairness, connection limits, speed limits, retries, and pause/resume. Protocol adapters own their wire behavior. HTTP ranges and BitTorrent pieces have different integrity and scheduling rules, so share job management without forcing them into identical transfer code. A URL, magnet link, torrent file, Metalink file, and text list are input types that the same app can accept.

### CLI experience

Use a Docker-like command surface over the persistent service. The service assigns stable job IDs; commands and UI actions target those IDs. `ps` shows active and queued work by default, while `ps -a` includes completed and failed jobs. The CLI should print a job ID immediately after `add`, support machine-readable JSON, and show human-readable progress by default. Every command must work while the UI is closed.

```text
dxo serve
dxo add -o FILE [-parts N] URL
dxo ps [-a] [-json]
dxo inspect JOB_ID
dxo pause JOB_ID
dxo resume JOB_ID
dxo cancel JOB_ID
```

`pause` stops network work and keeps the job record. The current implementation restarts transfer bytes from zero on `resume`; verified partial byte retention is the next engine task. `cancel` keeps the record. The standalone `get` and `site` commands remain direct prototypes, and `site` is not yet in the shared queue.

For HTTP byte ranges, validate `206 Partial Content`, `Content-Range`, size, and resource validators before writing. Use a single stream when ranges are unsupported. For durable resume, persist a manifest with URL, final URL, size, strong ETag or Last-Modified, ranges completed, and checksums; revalidate on restart and restart safely when the resource changed. [HTTP range behavior](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/Range_requests), [If-Range](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/If-Range)

### Features to take from aria2

| Capability | Product behavior | Priority |
| --- | --- | --- |
| Session persistence and batch input | Jobs survive restarts; add many URLs from a text file or stdin | Foundation |
| Multi-source downloads | Mirrors for one file, with source health and integrity checks | After reliable resume |
| Checksums and Metalink | Verify whole files and chunks where hashes exist; use listed mirrors | After multi-source HTTP |
| FTP and SFTP | Add protocol adapters under the same queue and controls | After HTTP/HTTPS stability |
| BitTorrent and magnet links | Separate adapter with piece verification and file selection | Later major milestone |
| Local control API | Allow scripts, CLI, UI, and extensions to manage the same jobs | Foundation |
| Proxy, authentication, headers | Per-job settings with careful credential storage | Before broad beta |
| Bandwidth and connection controls | Global and per-host limits, scheduling, speed profiles | Before broad beta |

aria2's RPC and session design are useful references, but its current repository is marked GPL-2.0. Decide on licensing and distribution implications before bundling aria2 or copying its implementation. The current Go code is an independent starting point. [aria2 repository](https://github.com/aria2/aria2), [aria2 RPC/session documentation](https://aria2.github.io/manual/en/html/aria2c.html)

### Known-site media support

Use yt-dlp as the first optional site extractor adapter. It maintains extractors for many sites, including embedded players, and documents stable machine-facing output such as JSON, `--print`, and progress templates. The current CLI `dxo site URL` invokes an installed `yt-dlp` executable with fixed arguments. It does not yet appear in the shared queue. Submit it as a site job so both CLI and UI can inspect and control it. Let yt-dlp handle site extraction, formats, playlists, manifests, and media merging initially; the Go HTTP engine remains responsible for ordinary file downloads. Do not feed short-lived, authenticated media URLs to the generic range engine without carrying their required headers and expiry rules. [yt-dlp project and integration guidance](https://github.com/yt-dlp/yt-dlp)

Site support should be described as best effort: yt-dlp's supported-site list warns that listed sites can break when sites change. Provide `list-formats`, format selection, single item versus playlist, audio-only, subtitles, and metadata only after the basic adapter is stable. Never silently download a whole playlist from a single URL. Make authentication optional and explicit; store credentials or cookies only with user consent and protect them with the OS credential store. Avoid built-in DRM circumvention. [yt-dlp supported sites](https://github.com/yt-dlp/yt-dlp/blob/master/supportedsites.md)

The yt-dlp source is under the Unlicense, but some distributed executables carry other licenses, including GPLv3+ for certain bundled builds. Review the exact artifact and its dependencies before shipping it with a paid installer. The initial adapter requires the user to install yt-dlp separately. [yt-dlp licensing notes](https://github.com/yt-dlp/yt-dlp#licensing)

## Browser delivery

| Browser | Initial integration | Later integration |
| --- | --- | --- |
| Chrome | Manifest V3 context menu / toolbar, native messaging | Optional download detection and handoff |
| Edge | Same shared WebExtension code, separately packaged and registered host | Optional download detection and handoff |
| Firefox | Shared UI with Firefox manifest and native host registration | Optional download detection and handoff |
| Safari on macOS | Safari Web Extension inside a signed macOS app | Broader handoff after platform testing |

Start with “Download with Dexo” on a link and a toolbar action for the current URL. These submit jobs to the same queue visible in the CLI and UI. Automatic interception comes after explicit handoff works reliably: browser download events, permissions, credentials, and cancellation differ by browser. Safari needs its containing macOS app and separate packaging. Sources: [Chrome native messaging](https://developer.chrome.com/docs/extensions/develop/concepts/native-messaging), [Edge native messaging](https://learn.microsoft.com/en-us/microsoft-edge/extensions/developer-guide/native-messaging), [Firefox native messaging](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/Native_messaging), [Safari Web Extensions](https://developer.apple.com/documentation/safariservices/safari-web-extensions).

## Milestones and acceptance gates

1. **Reliable HTTP engine:** bounded parallel ranges, validated joining, single-stream fallback, clear errors, and local test coverage. This repository starts here. Next: persistent resume, retries, checksums, progress events, and redirect/security tests.
2. **One product, two controls:** persistent job service and queue, CLI commands, and desktop UI all operating on the same jobs. Acceptance: add a job in the CLI, see it in the UI, pause there, and resume from the CLI after an app restart.
3. **Expanded inputs and protocols:** batch URLs, mirrors, Metalink with hashes, then FTP/SFTP. Move the optional yt-dlp site adapter into the shared queue. Each must use the same job controls. Add BitTorrent/magnet support as its own adapter after the engine and desktop app are stable.
4. **Browser handoff:** Chrome and Edge first, then Firefox, then Safari/macOS. Installer registers native hosts. Confirm a user-selected URL arrives in the shared queue, downloads, and reports success or failure. Test fresh installation and uninstall.
5. **Polish and beta:** scheduling, categories, per-host limits, proxy support, accessible UI, crash recovery, signed packages, auto-update, and privacy policy. Test slow, changing, misbehaving, authenticated, and range-free servers on each OS.
6. **Paid features:** enable only after free core and support costs are understood. Add account/license recovery, payment flow, offline grace period, and clear feature disclosure.

Site media support is now an explicit adapter track. Its source maintenance stays with yt-dlp while the product owns job control and user experience. FTP and other protocols can follow user demand.

## Free and paid proposal

Keep core downloading genuinely useful: unlimited download count and size, resume, basic queue, CLI/UI parity, browser handoff, supported protocols, and up to four connections per HTTP job free. Offer a **Pro** tier with advanced schedules and rules, bandwidth profiles, batch organization, and up to sixteen HTTP connections where useful. A starting pricing experiment is **US$15/year for up to three devices**, with local pricing considered after beta feedback. This is a hypothesis, not a published price. Do not claim more connections always means faster downloads; cap concurrency per host and honor server limits. Avoid ads, telemetry by default, paywalling recovery, or making the CLI less capable than the UI at the same tier.

## Immediate next build slice

Add resumable range state and progress reporting to the existing local job service and CLI. Then build the desktop UI and site adapter against that same service. Expose a small versioned native messaging bridge (`ping`, `enqueue`, `status`) with input validation and install-time browser registration, and build the first extension around that contract.
