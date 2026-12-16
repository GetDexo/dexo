# Dexo build status

This tracks the first public desktop release. A feature is done only when its CLI and UI paths use the same job service and have been checked on Windows, macOS, and Linux where applicable.

| Area | Current state | Release gate |
| --- | --- | --- |
| HTTP(S) engine | Parallel validated ranges; verified completed-part resume; one-stream fallback; live progress; optional expected SHA-256 verification | Retries and rate or connection limits |
| Job service and CLI | Persistent records; add/list/inspect/pause/resume/cancel; auto-start | Test shutdown/restart and large queue behavior on all three OSes |
| Desktop UI | Local control panel with live HTTP progress, checksum input, and queue controls | Accessibility review and desktop packaging |
| Site downloads | yt-dlp jobs share queue and CLI/UI controls | Format selection, progress, dependency setup, site testing |
| Browser extensions | Chrome, Edge, Firefox explicit handoff, recent-job popup, unsigned archives | Browser store release, signed Safari macOS container and packaging |
| Other inputs | Bounded batch URLs are queued by `dxo batch`; Metalink v4 parser exists | Wire Metalink into the queue; mirrors, FTP/SFTP; BitTorrent and magnets after core stability |
| Installation | Cross-platform CI builds and portable archives; native host install and safe uninstall | Signed installers, service registration, browser store releases, Safari packaging |
| Open-source project | Public Apache-2.0 repository, contribution guide, privacy note, private security reporting | Optional donation link and release notes |

All features remain free. Donations are optional and do not affect the download queue or recovery.
