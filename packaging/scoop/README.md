# Scoop installation on Windows

This manifest installs the published **v0.2.23** portable ZIP for either x64 or ARM64 Windows. Scoop verifies the ZIP's SHA-256 before extracting it, adds `dxo` and `dexo-host-install` to your PATH, and creates a **Dexo** Start Menu shortcut for the desktop launcher. The release binaries are currently unsigned.

Install [Scoop](https://scoop.sh/) first. In PowerShell, install the manifest from this repository:

```powershell
scoop install https://raw.githubusercontent.com/GetDexo/dexo/main/packaging/scoop/dexo.json
dxo version
dxo doctor
dxo ui
```

The URL works after this manifest is merged into `main`. While working from a clone, use `scoop install .\packaging\scoop\dexo.json` from the repository root. This manifest is pinned to v0.2.23; it does not create a Scoop bucket or automatically track later releases.

## Browser integration

The extension and native host are separate parts. Load the Chrome, Edge, or Firefox extension as described in [the browser guide](../../docs/BROWSER.md), then register the native host with the real Chrome or Edge extension ID:

```powershell
$dexoHost = Join-Path (scoop prefix dexo) 'dexo-native-host.exe'
dexo-host-install -host $dexoHost -chrome-id CHROME_EXTENSION_ID
dexo-host-install -host $dexoHost -edge-id EDGE_EXTENSION_ID
dexo-host-install -host $dexoHost -firefox
dxo doctor
```

Run only the commands for browsers you use. `scoop prefix dexo` points through Scoop's stable `current` directory, so registrations keep the same path when Scoop replaces the installed version. This does not publish the extensions to browser stores.

## Upgrade and remove

Before replacing or removing Dexo, run `dxo shutdown` and wait for it to finish. This pinned manifest needs an updated manifest for a future release; a separate Scoop bucket would allow ordinary `scoop update dexo` after that bucket is published. Keep using Scoop for package changes, not the bundled `dexo-install.exe` or `dxo update install`.

Before uninstalling, remove only the browser registrations you created:

```powershell
dexo-host-install -uninstall -chrome -edge -firefox
scoop uninstall dexo
```

You can omit unused browser flags. The Scoop uninstall removes the app files, CLI shims, and Start Menu shortcut. Dexo's job history, downloaded files, partial data, and local API token are stored outside the app directory and are not removed by Scoop. See [the installation guide](../../docs/INSTALL.md) for the regular portable installer path.

To validate a new release manifest against the published ZIPs before committing it, run `python3 scripts/verify_scoop_manifest.py --release-dir /path/to/downloaded/release/files` from the repository root. The directory must include both Windows ZIPs and `SHA256SUMS`.

Maintainers can run the opt-in **Public Windows Scoop install smoke** GitHub Actions workflow after merging a manifest change. It installs from the public release URL on a disposable Windows runner, checks the CLI shims and desktop shortcut, then uninstalls. It does not modify a user's machine.

To refresh this manifest and the Homebrew formula together after a release,
download its six portable archives and `SHA256SUMS` into one directory and run:

```sh
python3 scripts/update_package_manifests.py --version vX.Y.Z --release-dir /path/to/release
```

The command verifies checksums and archive contents before
writing either file. Review and commit both changes together.
