# Dexo build status

This tracks the first public desktop release. A feature is done only when its CLI and UI paths use the same job service and have been checked on Windows, macOS, and Linux where applicable.

| Area | Current state | Release gate |
| --- | --- | --- |
| HTTP(S) engine | Parallel validated ranges; verified completed-part resume; one-stream fallback; live progress; bounded transient retries; per-job and shared global speed limits; SHA-256 checks; HTTP proxy; up to eight ordered file mirrors with separate resumable partials | Test slow, changing, and hostile servers on all three OSes |
| Job service and CLI | Persistent records; add/list/inspect/watch/pause/resume/cancel/remove finished history; authenticated graceful shutdown; scheduled starts; categories; auto-start; concurrent jobs and persisted per-host limits | Test shutdown/restart and large queue behavior on all three OSes |
| Desktop UI | Local control panel with live progress, checksum, mirror and proxy inputs, scheduled starts, categories, selected local torrent files, Metalink and batch submission, and queue controls. Keyboard focus and open job details survive polling; contrast and narrow-width layout were reviewed | Installed desktop packaging and live service browser review on each OS |
| Site downloads | yt-dlp jobs share queue and CLI/UI controls; format listing and selection; live current-item progress | Dependency setup and broad site testing |
| Browser extensions | Chrome, Edge, Firefox explicit handoff and optional download-event handoff, recent-job popup, unsigned archives. Chrome has a real browser/native-host smoke; Firefox background handoff now has a native-host and service integration smoke | Real installed Firefox and Edge testing, browser store release, signed Safari macOS container and packaging |
| Other inputs | Bounded batch URLs; Metalink v4 HTTP(S) manifests with mirror fallback; anonymous FTP, SSH-agent SFTP, and BitTorrent v1 magnet/local torrent jobs in shared queue. Local torrent file selection has metadata preview, selected-byte progress, and CLI/UI controls; local seeder restart and two-peer handoff tests passed, with path containment tested on all three desktop systems | Add authenticated FTP/FTPS with credential storage; magnet metadata preview and selection remain unsupported |
| Installation | Cross-platform CI builds, verified portable archives, per-user installer, optional browser app-window launcher, optional macOS/Linux desktop launcher and Windows Start Menu shortcut, opt-in per-user service autostart, and safe native host uninstall | Signed installers, live autostart lifecycle verification on each OS, browser store releases, Safari packaging |
| Credential vault | Native Windows Credential Manager, macOS Keychain, and Linux Secret Service adapters; live round trips passed on Windows CI, local macOS, and a Linux container. CLI and UI can queue HTTPS Basic file jobs while persisting only opaque vault references | Authenticated FTP/FTPS and locked-vault/restart testing across platforms |
| Open-source project | Public Apache-2.0 repository, contribution guide, privacy note, private security reporting | Optional donation link and release notes |

All features remain free. Donations are optional and do not affect the download queue or recovery.
