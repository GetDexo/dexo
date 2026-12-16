# Dexo build status

This tracks the first public desktop release. A feature is done only when its CLI and UI paths use the same job service and have been checked on Windows, macOS, and Linux where applicable.

| Area | Current state | Release gate |
| --- | --- | --- |
| HTTP(S) engine | Parallel validated ranges; verified completed-part resume; one-stream fallback | Progress, retries, limits, user checksum verification |
| Job service and CLI | Persistent records; add/list/inspect/pause/resume/cancel; auto-start | Test shutdown/restart and large queue behavior on all three OSes |
| Desktop UI | Local control panel integrated | Accessible progress and errors, desktop packaging |
| Site downloads | Direct yt-dlp adapter | Queue integration, formats/playlists, cancellation, clear dependency flow |
| Browser extensions | In development | Chrome, Edge, Firefox explicit handoff; Safari macOS container and packaging |
| Other inputs | Planned | Batch URLs, mirrors, FTP/SFTP, Metalink; BitTorrent and magnets after core stability |
| Installation | Cross-platform CI builds | Signed installers, service registration, extension native host registration, clean uninstall |
| Open-source project | Apache-2.0 selected; public repository | Contribution guide, security process, optional donation link, release notes and privacy policy |

All features remain free. Donations are optional and do not affect the download queue or recovery.
