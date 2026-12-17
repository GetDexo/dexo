# Install Dexo from a release archive

Run `dxo doctor` after installation to check the current CLI/service binary, adjacent desktop launcher, optional `yt-dlp`, `ffmpeg`, and `ffprobe` executables, the recommended Deno JavaScript runtime for YouTube, local service status, and Chrome, Edge, and Firefox native host registrations. It only reads local state and does not start the service or create a token. Missing `yt-dlp` affects site downloads; install it separately. YouTube extraction also needs a supported JavaScript runtime and yt-dlp-ejs scripts; Deno 2.3 or newer is recommended, while other sites can work without it. Dexo also enables installed Node 22+ as an alternative for yt-dlp site operations and discovers it in common tool directories. Doctor reports a compatible Node installation when Deno is missing or too old, but cannot verify the EJS scripts or site access. See [yt-dlp's EJS setup guide](https://github.com/yt-dlp/yt-dlp/wiki/EJS). Missing `ffmpeg` or `ffprobe` affects audio extraction and some media formats. Install FFmpeg from your operating system's package manager or the [FFmpeg download page](https://ffmpeg.org/download.html). Dexo checks `PATH` first, then common package-manager locations such as `/opt/homebrew/bin` and `~/.local/bin`, so a desktop launch can find these tools even when its `PATH` is shorter than your terminal's. For other install locations, add the tool directory to the Dexo service's `PATH` and restart the service. Run `dxo doctor` from the same launch environment if a site job still reports a missing tool. For missing browser registrations, load the extension and run `dexo-host-install` with its actual extension ID as described below. On Windows, doctor also checks each per-user registry value; if it cannot read the registry, it reports that check as incomplete. Doctor does not test network access, extension store installation, Safari integration, or whether a particular site is supported.

On macOS and Linux, Dexo requires an existing service `token` file to be a regular file readable only by its owner. If an older or manually copied token has broader permissions, run `chmod 600` on that file before starting Dexo. A symlink or device at the token path is rejected. The generated token already uses owner-only permissions.

Run `dexo-install status` to inspect the helper-managed installation at the default location, or `dexo-install status -to /absolute/path` for a custom location. Add `-json` for structured output. This command reads the installation receipt and file hashes, desktop launcher, autostart entry, and Chrome, Edge, and Firefox native-host registrations. It does not change files, registry values, or running processes. `not_installed` means the target directory is absent; `foreign` means an existing entry cannot be attributed to this installation; `modified` means a receipt-owned item differs; `missing` means a receipt-owned launcher or autostart entry is gone; and `incomplete` means a Windows browser manifest and registry pointer disagree. `absent` means an optional entry was not found, while `error` reports a read or environment failure. A status report can contain several of these states at once. The command reports local installation state, not whether the service is currently running or whether a browser extension is installed.

Dexo ships portable archives with a per-user installation helper and an unsigned Windows setup executable. There is no signed system installer or browser-store extension release yet. Choose the archive for your operating system and CPU architecture from a release, and verify it against `SHA256SUMS` before extracting it. Verify the Windows setup against `INSTALLER_SHA256SUMS`. Release drafts are for maintainer review and are not public downloads.

### Install a Linux package

The [v0.2.34 release](https://github.com/GetDexo/dexo/releases/tag/v0.2.34) includes `.deb` and `.rpm` packages for amd64 and arm64. Download the file matching your processor and verify it against `GORELEASER_SHA256SUMS`. Install the downloaded local file with `sudo apt install ./dexo_0.2.34_linux_amd64.deb` on Debian/Ubuntu or `sudo dnf install ./dexo_0.2.34_linux_amd64.rpm` on Fedora; substitute `arm64` in the filename for an ARM64 system. Run `dxo doctor`, then `dxo ui`. Uninstall with `sudo apt remove dexo` or `sudo dnf remove dexo`. Package updates currently require downloading a newer release file. A signed apt/dnf repository is planned. These system packages are managed by apt/dnf; do not run the bundled per-user `dexo-install` helper for them. Browser extensions still need their native hosts registered separately after installation.

### Install the Chocolatey local package

For x64 Windows, the [v0.2.34 release](https://github.com/GetDexo/dexo/releases/tag/v0.2.34) also includes `dexo.0.2.34.nupkg` and `CHOCOLATEY_SHA256SUMS`. Download both to one folder and verify the package hash with `Get-FileHash`. In an administrator PowerShell in that folder, run `choco install dexo --source . --version 0.2.34 -y`. This uses Chocolatey to download the official Windows setup file, verify its pinned SHA-256, and install Dexo for the current Windows account. The release package was packed, installed, and uninstalled on an isolated Windows runner. Uninstall with `choco uninstall dexo -y`. The community Chocolatey listing is still pending, so `choco install dexo` without the local `--source .` path does not identify this package yet. Use Scoop or the portable ZIP for Windows ARM64.

Run `dxo update check` to compare your installed `dxo` version with the
latest public GitHub release. Use `dxo update check -json` for machine-readable
output. The check makes one bounded, read-only HTTPS request to the public
[GitHub latest-release API](https://docs.github.com/en/rest/releases/releases#get-the-latest-release).
The desktop UI also has a **Check for updates** button. It makes the same
read-only comparison when clicked and shows a link to the release page. For a
helper-managed installation, **Install verified update** asks for confirmation,
rechecks the selected version, verifies the public archive, and hands the
installation to the external helper after the service stops. Active downloads
return to the saved queue. Read the reported `update-result.txt` and restart
Dexo after the helper finishes. Homebrew, Scoop, apt, and dnf installations must be
updated through their package managers.
It ignores drafts and prereleases, verifies the release
tag as semantic version data, and never downloads or installs a binary.
Development builds (`dev`) report an unknown comparison rather than claiming
an update is available. If GitHub has no public release or cannot be reached,
the command reports an error. If GitHub's unauthenticated API rate limit is
exhausted, you can set `DEXO_GITHUB_TOKEN` to a GitHub token with public
repository read access for the check and update commands. Dexo sends it only
to the fixed GitHub Releases API endpoint and does not write it to disk.

### Install a public update

The following commands are **opt-in**. They use the latest stable public
release and leave job history and the service token outside the installation
folder. First stop the service and wait for `dxo shutdown` to return:

```sh
dxo shutdown
dxo update install
```

On Windows use the same commands in PowerShell. If Dexo was installed to a
custom directory, pass `-to` with that directory. `dxo update install`
refuses to start while the local service is running. It downloads
`SHA256SUMS` and the matching operating-system/CPU archive from fixed HTTPS
GitHub release URLs, checks the archive's SHA-256, and unpacks regular files
into a new directory under your user cache. Archive extraction rejects path
traversal, symlinks, duplicate paths, and oversized content. The updater then
runs the verified release's `dexo-install` from outside the installation **after the CLI exits**,
so Windows can release the old executable before replacement. The installed
helper verifies its receipt and refuses modified or foreign installations.
For an existing managed installation, it restores the previous files if the
staging swap or a later launcher, autostart, or browser-registration step
fails. If the installer is interrupted during the swap, rerun the new
`dexo-install install` command: it verifies and restores the old installation
from the target-specific `.dexo-backup` directory before retrying. It will
leave a foreign or modified target untouched and report the backup path for
manual inspection. After a successful swap, the old copy is moved away from
the recovery path before cleanup. If cleanup fails, the new installation stays
valid and the error reports where the obsolete copy remains. The command
prints a path to `update-result.txt`; read that file to confirm `installed`
before starting Dexo again. If it says `failed`, inspect `update-log.txt` in
the same directory and run `dexo-install status`. The prepared release stays
in the cache for inspection; delete it when no longer needed.

Use `dxo update prepare [-dir DIR]` to fetch, verify, and extract the release
without installing it. It prints the external `dexo-install install -from ...`
command to run after stopping the service. This path is useful if you prefer
to inspect the archive or run the installer yourself. The new installer must
be run from outside the destination folder on Windows.

The checksum is a corruption and consistency check of files served by the
same GitHub release; it is **not a publisher signature**. HTTPS and control
of the `GetDexo/dexo` release account remain part of the trust model. There
is no unattended update or silent restart of downloads.

The archive and per-user installation include third-party license texts in `third_party/NOTICES.md`, and source copies for the MPL 2.0 modules listed in `third_party/SOURCE.md`.

## Verify the archive

On Linux, run `sha256sum -c SHA256SUMS`. On macOS, run `shasum -a 256 -c SHA256SUMS`. The command verifies every archive listed in the file, so keep only the archive you downloaded or check its one line. On Windows, run `Get-FileHash .\dexo-VERSION-windows-ARCH.zip -Algorithm SHA256` in PowerShell and compare the result with the matching line of `SHA256SUMS`.

## macOS and Linux

Homebrew users can install the pinned public v0.2.34 release through the
[repository tap and setup guide](../packaging/homebrew/README.md). Homebrew
manages this installation independently of the helper below. The following
portable helper instructions apply outside Homebrew.

For a one-command, per-user macOS or Linux installation, download and review
the [shell installer](../site/install.sh), then run it:

```sh
curl -fsSL https://getdexo.net/install.sh -o dexo-install.sh
sh dexo-install.sh
```

The script detects the operating system and CPU, reads the latest public
release, downloads its archive and `SHA256SUMS` over HTTPS, verifies the
archive's SHA-256, and invokes the bundled `dexo-install` helper. It does not
request administrator access. Use `--version vX.Y.Z` to pin a release,
`--to /absolute/path` to choose a destination, `--no-desktop` for a CLI-only
installation, or `--autostart` for per-user login startup. It refuses unknown
architectures, a checksum mismatch, unexpected archive paths, and existing
installations that the helper cannot verify. The downloaded script itself is
source code; inspect it before running it. The archive checksum establishes
consistency with the release manifest, not a publisher signature.

Extract `dexo-VERSION-OS-ARCH.tar.gz` into a temporary directory you own. From the extracted archive folder, run:

```sh
./dexo-install install
```

The helper installs to `~/Applications/Dexo` on macOS or `~/.local/share/dexo` on Linux. To select a different location, pass `-to /absolute/path`. It copies the CLI, native host, host registration tool, installer, extension source, and docs together. It will upgrade an existing helper-managed installation only when all recorded files are unchanged. It refuses to replace a foreign directory, modified file, or symlink.

If you have an unfinished torrent job from a release without output ownership
markers, the newer engine cannot safely resume it. Its existing files remain
in place. See [torrent upgrade recovery](TORRENT.md#upgrading-an-unfinished-torrent-job)
before restarting that job.

Add `-desktop` to create a per-user launcher: `~/Applications/Dexo.app` on macOS or `dexo.desktop` in your XDG user applications directory on Linux. The launcher starts the installed `dexo-desktop` binary. Dexo checks the launcher before an upgrade or removal and refuses to overwrite foreign or modified files. An upgrade keeps an existing launcher even if you omit `-desktop` later.

Add `-autostart` to start `dxo serve` automatically at your next login. On macOS the helper writes `~/Library/LaunchAgents/net.getdexo.service.plist`. On Linux it writes `net.getdexo.service.desktop` in the XDG user autostart directory (`$XDG_CONFIG_HOME/autostart`, or `~/.config/autostart`). Linux desktop environments must support XDG autostart; this does not start the service at a headless login. Installation does not start a process immediately, and `dxo shutdown` stops the current service until the next login. The helper checks exact entry contents before upgrades and removal, preserves the option in its receipt, and refuses a foreign or modified entry.

If you already know the installed Chrome or Edge extension ID, use `./dexo-install install -chrome-id ID` or `-edge-id ID`; add `-firefox` to register Firefox. These options run the included native host registration tool with the installed host path. It refuses foreign browser manifests, and on Windows it also refuses foreign registry values. You can register the hosts later with `dexo-host-install` as shown below.

Run `./dxo version` from the installed folder, then `./dxo ui` to open the local control panel. Run `./dexo-desktop` for a separate app-style window when Chrome, Edge, or Chromium is installed; see [DESKTOP.md](DESKTOP.md). To use `dxo` from any directory, add the installed folder to your shell's `PATH` or create a symlink to its `dxo` binary from a directory already on `PATH`.

For Chrome or Edge, first load the included unpacked extension and note its extension ID. Then register the host with the actual ID:

```sh
./dexo-host-install -host "$PWD/dexo-native-host" -chrome-id CHROME_EXTENSION_ID
./dexo-host-install -host "$PWD/dexo-native-host" -edge-id EDGE_EXTENSION_ID
```

For Firefox, run `./dexo-host-install -host "$PWD/dexo-native-host" -firefox` after loading the included extension. See [BROWSER.md](BROWSER.md) for the development extension workflow and browser-specific limits. On macOS, these unsigned early builds may require you to explicitly allow them in system security settings. A separate unsigned Safari developer package can be built from source; see [SAFARI.md](SAFARI.md). Public Safari distribution still needs Apple signing.

## Windows

Windows users with Scoop can install the pinned v0.2.34 release through the [Scoop manifest and setup guide](../packaging/scoop/README.md). Scoop installs CLI shims and a Start Menu shortcut and verifies the archive hash. The following portable helper instructions apply outside Scoop.

For a guided per-user installation on x64 Windows, download `dexo-v0.2.34-windows-amd64-setup-unsigned.exe` and `INSTALLER_SHA256SUMS` from the [v0.2.34 release](https://github.com/GetDexo/dexo/releases/tag/v0.2.34). Verify the executable's SHA-256, then run it normally. It installs to `%LOCALAPPDATA%\Dexo\app`, adds a Start Menu shortcut and an Add/Remove Programs entry, and registers the Firefox native host. Stop a running Dexo service before upgrading or uninstalling. The executable is **unsigned**, and Windows may show an unrecognized-app warning. Public setup checks are tracked in [build status](STATUS.md). For Windows ARM64, use the portable ZIP or Scoop manifest.

Extract `dexo-VERSION-windows-ARCH.zip` to a temporary directory. Open PowerShell in the extracted archive folder and run `.\dexo-install.exe install`. The default destination is `%LOCALAPPDATA%\Dexo\app`; use `-to C:\path\to\folder` for another location. Run `.\dxo.exe version` and `.\dxo.exe ui` from the installed folder, or `.\dexo-desktop.exe` for a separate app-style window when Edge, Chrome, or Chromium is installed. Add that folder to your user `PATH` if you want to run `dxo` from any terminal. Keep the binaries together.

The same `-chrome-id ID`, `-edge-id ID`, and `-firefox` install options register browser hosts after the files are copied. On Windows, the helper refuses to overwrite an unrelated browser registry value.

Add `-desktop` to install a per-user **Dexo** shortcut in the Windows Start Menu. The helper creates it through the Windows Shell Link API and records its exact file hash in the installation receipt. It refuses to replace or remove a shortcut whose bytes have changed. You can also launch `dexo-desktop.exe` directly.

Add `-autostart` to start `dxo.exe serve` at your next Windows sign-in. The helper writes only `DexoService` under your own `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` registry key. It checks that an existing value exactly matches this installation before replacing or removing it. It does not run the service immediately or require administrator access.

After loading the included Chrome or Edge unpacked extension and finding its ID, register the native host:

```powershell
.\dexo-host-install.exe -host "$PWD\dexo-native-host.exe" -chrome-id CHROME_EXTENSION_ID
.\dexo-host-install.exe -host "$PWD\dexo-native-host.exe" -edge-id EDGE_EXTENSION_ID
.\dexo-host-install.exe -host "$PWD\dexo-native-host.exe" -firefox
```

Windows may warn that an unsigned early build is unrecognized. Verify its checksum and source before choosing to run it.

## Upgrade and remove

For an upgrade, run `dxo shutdown` and wait for it to report that the service stopped. Active downloads return to the saved queue and resume when the service starts again. Then extract the newer release and run its `dexo-install install` command. Re-register browser hosts if the binary path changes. Jobs and the private API token live outside the installation folder in the per-user config directory (`DEXO_HOME` can override it).

To remove a helper-managed installation, run `dexo-install uninstall` with the same `-to` path you used for installation (or omit `-to` for the default path). Pass `-chrome`, `-edge`, and/or `-firefox` to remove host registrations that point to this installation. It refuses to remove browser registrations pointing elsewhere. Run the uninstaller from an extracted release folder or a copy outside the installation folder on Windows, because Windows cannot remove a running executable. Stop any running Dexo process first.

If the installer created a desktop launcher, uninstall removes it automatically after verifying its contents. A modified or foreign launcher is left in place and reported as an error.

An installation made with `-autostart` retains that setting across upgrades and removes its startup entry automatically on uninstall. You may also pass `-autostart` to uninstall to remove a matching entry from an older installation. An entry that points elsewhere or has changed is left in place and reported as an error. Stop the service with `dxo shutdown` before uninstalling; removing startup registration does not stop an already running process.

For a manual installation, stop `dxo serve`, then unregister the browser hosts **before** removing the installation folder:

```sh
./dexo-host-install -uninstall -chrome -edge -firefox
```

On Windows use `.\dexo-host-install.exe -uninstall -chrome -edge -firefox` in PowerShell. Select only the browsers you registered if you prefer. The command is safe to repeat: it removes only Dexo's matching per-user manifests. On Windows, it also removes a registry default value only if that value points to Dexo's expected manifest path; a different value is left in place and reported as an error.

After unregistering, remove any `PATH` entry or symlink you added. You may retain the Dexo config directory to keep job history and resumable partial data, or delete it if you want that data removed. The helper never removes that data. Manual installations can be removed by deleting their directory after unregistering browser hosts.
