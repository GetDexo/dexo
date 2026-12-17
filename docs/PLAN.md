# Dexo download manager plan

## Product direction

Build one privacy-conscious, dependable download manager for Windows, macOS, and Linux on common x64 and ARM64 systems. Its CLI and desktop UI are two controls for the same installed product, engine, job database, and settings. A download added in either interface appears in both. Browser extensions, OS share actions, and an optional local automation API are additional ways to submit jobs. Mobile operating systems, every CPU architecture, and every browser are later compatibility targets, not a launch promise. Dexo is free and open source under Apache-2.0, with optional donations and no paywalled features.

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
dxo add [-o FILE] [-parts N] URL
dxo ps [-a] [-json]
dxo inspect JOB_ID
dxo pause JOB_ID
dxo resume JOB_ID
dxo cancel JOB_ID
```

`pause` stops network work and keeps the job record. Validated HTTP ranges retain completed parts for verified resume; servers without safe ranges restart from zero. `cancel` keeps the record. The standalone `get` and `site` commands remain direct one-shot alternatives.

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

Use yt-dlp as the first optional site extractor adapter. It maintains extractors for many sites, including embedded players, and documents stable machine-facing output such as JSON, `--print`, and progress templates. `dxo add -type site URL` submits it to the shared queue; `dxo site URL` remains a direct one-shot command. Let yt-dlp handle site extraction, formats, playlists, manifests, and media merging initially; the Go HTTP engine remains responsible for ordinary file downloads. Do not feed short-lived, authenticated media URLs to the generic range engine without carrying their required headers and expiry rules. [yt-dlp project and integration guidance](https://github.com/yt-dlp/yt-dlp)

Site support should be described as best effort: yt-dlp's supported-site list warns that listed sites can break when sites change. Provide `list-formats`, format selection, single item versus playlist, audio-only, subtitles, and metadata only after the basic adapter is stable. Never silently download a whole playlist from a single URL. Make authentication optional and explicit; store credentials or cookies only with user consent and protect them with the OS credential store. Avoid built-in DRM circumvention. [yt-dlp supported sites](https://github.com/yt-dlp/yt-dlp/blob/master/supportedsites.md)

The yt-dlp source is under the Unlicense, but some distributed executables carry other licenses, including GPLv3+ for certain bundled builds. Review the exact artifact and its dependencies before bundling it. The initial adapter requires the user to install yt-dlp separately. [yt-dlp licensing notes](https://github.com/yt-dlp/yt-dlp#licensing)

## Browser delivery

| Browser | Initial integration | Later integration |
| --- | --- | --- |
| Chrome | Manifest V3 context menu / toolbar, native messaging | Optional download detection and handoff |
| Edge | Same shared WebExtension code, separately packaged and registered host | Optional download detection and handoff |
| Firefox | Shared UI with Firefox manifest and native host registration | Optional download detection and handoff |
| Safari on macOS | Safari Web Extension inside a signed macOS app | Broader handoff after platform testing |

Start with “Download with Dexo” on a link and a toolbar action for the current URL. These submit jobs to the same queue visible in the CLI and UI. Automatic interception comes after explicit handoff works reliably: browser download events, permissions, credentials, and cancellation differ by browser. Safari needs its containing macOS app and separate packaging. Sources: [Chrome native messaging](https://developer.chrome.com/docs/extensions/develop/concepts/native-messaging), [Edge native messaging](https://learn.microsoft.com/en-us/microsoft-edge/extensions/developer-guide/native-messaging), [Firefox native messaging](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/Native_messaging), [Safari Web Extensions](https://developer.apple.com/documentation/safariservices/safari-web-extensions).

## Milestones and acceptance gates

1. **Reliable HTTP engine:** bounded parallel ranges, validated joining, single-stream fallback, verified resume, live progress, bounded retries, speed limits, optional SHA-256 checks, and a real slow-server range test. Next: broaden changing and hostile server tests across platforms.
2. **One product, two controls:** persistent job service and queue, CLI commands, and desktop UI all operating on the same jobs. Acceptance: add a job in the CLI, see it in the UI, pause there, and resume from the CLI after an app restart.
3. **Expanded inputs and protocols:** batch URLs, HTTP file mirrors, Metalink with mirrors and verification, anonymous FTP, vault-backed implicit FTPS and explicit AUTH TLS, SSH-agent SFTP, and BitTorrent v1 magnet/local torrent jobs use the shared queue. Local and magnet torrent file selection work in the CLI and UI.
4. **Browser handoff:** Chrome and Edge first, then Firefox, then Safari/macOS. Installer registers native hosts. Confirm a user-selected URL arrives in the shared queue, downloads, and reports success or failure. Test fresh installation and uninstall.
5. **Polish and beta:** scheduling, categories, per-host limits, proxy support, accessible UI, crash recovery, opt-in per-user service autostart, privacy policy, and an opt-in verified public-release updater are implemented. Signed packages remain open. Test changing, misbehaving, authenticated, and range-free servers on each OS.
6. **Open-source release:** ship source and reproducible build instructions under Apache-2.0. Add a contribution guide, issue templates, security disclosure path, and an optional donation link when an account is configured.
7. **Easy, trusted distribution:** move release builds to GoReleaser while preserving the verified portable archives and release checks. Produce `.deb` and `.rpm` packages that install through `apt` and `dnf`, maintain the Homebrew formula and Scoop manifest, add Chocolatey and Windows Package Manager distribution, and offer a checksum-verifying shell installer for macOS and Linux. Test installation, upgrade, and removal from each package format on a clean supported system. Publish repository feeds where needed for ordinary package-manager updates, with signing keys and rotation documented. Sign the Windows installer through a documented open-source signing program before advertising WinGet; see [Windows signing](WINDOWS_SIGNING.md).
8. **Signed Apple delivery:** use the Apple Developer account to sign the macOS app and Safari extension with the appropriate team, entitlements, and provisioning. Notarize a Developer ID build, staple the ticket, verify Gatekeeper acceptance and a real installed Safari-to-Dexo handoff, then publish the signed artifact. Keep signing certificates and App Store Connect keys in protected CI secrets, never in the repository.
9. **Findable downloads:** update getdexo.net to show tested install methods by OS and architecture, exact copyable commands, checksum and signature guidance, and clear labels for beta, unsigned, or unavailable methods. Link each method to its verified package or package-manager listing. Keep the website in sync with release automation and check that all advertised links resolve.

Site media support is now an explicit adapter track. Its source maintenance stays with yt-dlp while the product owns job control and user experience. FTP and other protocols can follow user demand.

## Free and donation-supported

All download features are free: unlimited download count and size, resume, queue, CLI/UI parity, browser handoff, supported protocols, and connection controls. Optional donations support maintenance without feature gates. Do not claim more connections always means faster downloads; cap concurrency per host and honor server limits. Avoid ads and telemetry by default.

## Immediate next build slice

Publish the Chrome, Edge, and Firefox extensions after publisher account setup, review of each store listing, and a fresh installed-browser handoff check. Sign and test the macOS and Windows desktop packages, then finish the Safari container's signed installation and native bridge check. Expand changing-server, credential-vault restart, site compatibility, graphical UI, and public torrent-peer testing across the supported desktop systems. The portable releases and opt-in updater are public; automatic background updates are not part of the current product.
