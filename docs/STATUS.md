# Dexo build status

This tracks the first sellable desktop release. A feature is done only when its CLI and UI paths use the same job service and have been checked on Windows, macOS, and Linux where applicable.

| Area | Current state | Release gate |
| --- | --- | --- |
| HTTP(S) engine | Parallel validated ranges; verified completed-part resume; one-stream fallback | Progress, retries, limits, user checksum verification |
| Job service and CLI | Persistent records; add/list/inspect/pause/resume/cancel; auto-start | Test shutdown/restart and large queue behavior on all three OSes |
| Desktop UI | Local control panel integrated | Accessible progress and errors, desktop packaging |
| Site downloads | Direct yt-dlp adapter | Queue integration, formats/playlists, cancellation, clear dependency flow |
| Browser extensions | In development | Chrome, Edge, Firefox explicit handoff; Safari macOS container and packaging |
| Other inputs | Planned | Batch URLs, mirrors, FTP/SFTP, Metalink; BitTorrent and magnets after core stability |
| Installation | Cross-platform CI builds | Signed installers, service registration, extension native host registration, clean uninstall |
| Commercial tier | Pricing hypothesis in plan | License and recovery flow, clear free/pro rules, purchase support and privacy policy |

The first public beta should ship before the commercial tier. No paid feature should gate basic recovery or a usable download queue.
