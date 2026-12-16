# Dexo build status

This tracks the first public desktop release. A feature is done only when its CLI and UI paths use the same job service and have been checked on Windows, macOS, and Linux where applicable.

| Area | Current state | Release gate |
| --- | --- | --- |
| HTTP(S) engine | Parallel validated ranges; verified completed-part resume; one-stream fallback; live progress; bounded transient retries; optional expected SHA-256 verification | Rate and connection limits |
| Job service and CLI | Persistent records; add/list/inspect/pause/resume/cancel; auto-start; concurrent jobs and persisted per-host limits | Test shutdown/restart and large queue behavior on all three OSes |
| Desktop UI | Local control panel with live HTTP progress, checksum input, Metalink and batch submission, and queue controls | Accessibility review and desktop packaging |
| Site downloads | yt-dlp jobs share queue and CLI/UI controls; format listing and selection; live current-item progress | Dependency setup and broad site testing |
| Browser extensions | Chrome, Edge, Firefox explicit handoff, recent-job popup, unsigned archives | Browser store release, signed Safari macOS container and packaging |
| Other inputs | Bounded batch URLs; Metalink v4 HTTP(S) manifests with mirror fallback; anonymous FTP and SSH-agent SFTP in shared queue | Authenticated FTP/FTPS with credential storage, BitTorrent and magnets |
| Installation | Cross-platform CI builds, verified portable archives, per-user installer and safe native host uninstall | Signed installers, service registration, browser store releases, Safari packaging |
| Open-source project | Public Apache-2.0 repository, contribution guide, privacy note, private security reporting | Optional donation link and release notes |

All features remain free. Donations are optional and do not affect the download queue or recovery.
