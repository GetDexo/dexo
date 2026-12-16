# Build Dexo archives

From the repository root with Go 1.23 or newer:

```sh
go run ./scripts/release -version v0.2.0 -out dist
```

The output directory must be empty. This builds `dxo`, `dexo-desktop`, `dexo-native-host`, `dexo-host-install`, and `dexo-install` for macOS, Linux, and Windows on amd64 and arm64, with `CGO_ENABLED=0`. It creates `.tar.gz` archives for macOS and Linux, `.zip` archives for Windows, and a `SHA256SUMS` file. The archives also contain the current browser extension source, install guidance, third-party notices, and the pinned source ZIPs described in [`third_party/SOURCE.md`](../../third_party/SOURCE.md). The build uses `-trimpath` and fixed archive timestamps.

For one target during development:

```sh
go run ./scripts/release -version v0.2.0 -targets darwin/arm64 -out /tmp/dexo-release-check
go run ./scripts/release/verify -version v0.2.0 -targets darwin/arm64 -dir /tmp/dexo-release-check
go run ./scripts/release/smoke -version v0.2.0 -dir /tmp/dexo-release-check
```

Run `go run ./scripts/release/verify -version v0.2.0 -dir dist` after a full build. It checks every archive against `SHA256SUMS`, rejects missing or unexpected output files, inspects archive paths and required binaries, documentation, and extension files, and runs `dxo version` from the archive for the machine's own operating system and architecture. Cross-platform archives are inspected but cannot be executed on the build host. The verifier requires the output directory to contain only the archives and `SHA256SUMS`.

The smoke command extracts the current platform's archive into a temporary home, installs and upgrades it, checks the installed desktop launcher, downloads a local fixture through the installed CLI, and confirms the completed job appears through both the CLI and authenticated UI API. A second transfer stalls after sending bytes so the smoke can verify that the UI's authenticated pause endpoint acts on a CLI-created job, the paused state survives a service restart, and the CLI resumes that same job to the exact expected bytes. It also verifies the UI shell and script, stops the service, and uninstalls the app. This is an API-level UI control check, not a graphical click test. It requires port `127.0.0.1:39009` to be free and refuses to use or stop an existing service. It does not launch a graphical browser window or modify your normal Dexo installation. Windows CI passes `-windows-autostart` to exercise the actual per-user Run entry through install, upgrade, status, and uninstall; that flag is rejected outside a Windows GitHub Actions runner because HKCU is not isolated by the temporary home.

On macOS or Linux, run the opt-in public update smoke from the repository root:

```sh
go run ./scripts/release/update_smoke
```

This builds a disposable `v0.0.0` archive from the current checkout, installs it under a temporary home, checks and prepares the latest public GitHub release, then exercises `dxo update install` and waits for its post-exit result. It verifies the installed version and receipt, injects a failing browser-host registration to check rollback, and simulates an interrupted upgrade with a verified `.dexo-backup` to check recovery. On Linux it also installs and verifies the per-user XDG autostart entry across the update and recovery, then checks its removal on uninstall. The fault checks use the installer built from the current checkout, since the public release may be older. It downloads the public release twice and needs GitHub access; it never uses the default installation path, browser profile, or Dexo service token. It removes the temporary home afterward. The [manual update smoke workflow](../../.github/workflows/update-smoke.yml) runs this on Ubuntu and macOS without making the public GitHub release service a dependency of every commit.

On Windows, run the matching opt-in smoke in PowerShell from the repository root:

```powershell
go run ./scripts/release/windows_update_smoke
```

It builds and installs a disposable old ZIP at an explicit temporary path, checks and prepares the latest public release, and waits for the detached post-exit updater to install it. It checks the installed version and receipt, forces a browser registration failure using a copied CLI in place of the registration helper, then verifies rollback and interrupted-upgrade recovery. It does not write a browser registration or use the default Dexo installation. The [manual Windows update workflow](../../.github/workflows/windows-update-smoke.yml) runs this check on a clean GitHub Windows runner so it does not depend on a developer's Windows installation or registry.

The opt-in [public cross-version upgrade smoke](../../.github/workflows/public-cross-version-upgrade-smoke.yml) tests the actual published v0.2.13 portable archive upgrading to v0.2.14 on Windows, macOS, and Linux. It checks each exact archive against its published SHA-256 file, installs v0.2.13 into a disposable home, completes a local HTTP fixture job, upgrades through `dxo update install`, and verifies v0.2.14, the installation receipt, queue history, and downloaded bytes. It then uninstalls and checks the downloaded file remains. The test refuses to run when Dexo's local service port is occupied; it never uses the default install path. Dispatch the workflow with explicit release tags; the target tag must be the latest public release because `dxo update` checks latest.

### Windows per-user installer preview

The optional NSIS wrapper embeds one already verified Windows portable archive,
then delegates install, upgrade, receipt verification, Start Menu ownership, and
uninstall to `dexo-install`. It writes only under the current user's
`%LOCALAPPDATA%` and `HKCU` and appears in Windows Add/Remove Programs. Build
from the checkout matching the archive's version, with Go and NSIS installed:

```powershell
./scripts/windows_installer/build.ps1 -Version v0.2.13 `
  -Archive ./dist/dexo-v0.2.13-windows-amd64.zip `
  -Checksums ./dist/SHA256SUMS `
  -Output ./dist/Dexo-v0.2.13-windows-amd64-setup.exe
```

The wrapper checks SHA-256 and runs the release archive verifier before
embedding files. Install normally or with `/S`; uninstall from Add/Remove
Programs or with `%LOCALAPPDATA%\Dexo\Uninstall.exe /S`. Close the Dexo
service before upgrading or uninstalling. The installer is **unsigned**. The
v0.2.13 release includes it under an `-unsigned.exe` filename and attaches a
separate `INSTALLER_SHA256SUMS` file. Reviewers should
verify that checksum before running setup. The opt-in
[Windows installer smoke](../../.github/workflows/windows-installer-smoke.yml)
builds a fresh payload on a disposable Windows runner and checks install,
receipt, CLI, Add/Remove Programs, and uninstall behavior. Signed Windows
distribution remains a separate release gate.

Pushing a `v*` tag triggers `.github/workflows/release.yml`. It first rejects
tags that disagree with the Safari app, extension, or XcodeGen source version.
It then tests and builds all six portable archives and three browser packages,
verifies them, and transfers the exact archives to a Windows runner. That
runner builds an unsigned installer from the verified Windows amd64 archive.
The final job rechecks all three checksum files and archive contents before
creating **one draft** GitHub release containing the portable, browser, and
installer files. A failed package or installer job prevents draft creation.
The workflow does not sign binaries or publish the release.
