# Install Dexo from a release archive

Dexo currently ships as portable archives. There is no signed installer, automatic update mechanism, or browser-store extension release yet. Choose the archive for your operating system and CPU architecture from a release, and verify it against `SHA256SUMS` before extracting it. Release drafts are for maintainer review and are not public downloads.

## Verify the archive

On Linux, run `sha256sum -c SHA256SUMS`. On macOS, run `shasum -a 256 -c SHA256SUMS`. The command verifies every archive listed in the file, so keep only the archive you downloaded or check its one line. On Windows, run `Get-FileHash .\dexo-VERSION-windows-ARCH.zip -Algorithm SHA256` in PowerShell and compare the result with the matching line of `SHA256SUMS`.

## macOS and Linux

Extract `dexo-VERSION-OS-ARCH.tar.gz` into a stable directory you own, such as `~/Applications/Dexo` on macOS or `~/.local/share/dexo` on Linux. The archive contains `dxo`, `dexo-native-host`, and `dexo-host-install` in one folder. Keep those binaries together so the browser host can start the service.

Run `./dxo version` from the extracted folder, then `./dxo ui` to open the local control panel. To use `dxo` from any directory, add that folder to your shell's `PATH` or create a symlink to its `dxo` binary from a directory already on `PATH`.

For Chrome or Edge, first load the included unpacked extension and note its extension ID. Then register the host with the actual ID:

```sh
./dexo-host-install -host "$PWD/dexo-native-host" -chrome-id CHROME_EXTENSION_ID
./dexo-host-install -host "$PWD/dexo-native-host" -edge-id EDGE_EXTENSION_ID
```

For Firefox, run `./dexo-host-install -host "$PWD/dexo-native-host" -firefox` after loading the included extension. See [BROWSER.md](BROWSER.md) for the development extension workflow and browser-specific limits. On macOS, these unsigned early builds may require you to explicitly allow them in system security settings. Safari integration is not packaged yet.

## Windows

Extract `dexo-VERSION-windows-ARCH.zip` to a stable directory, for example `%LOCALAPPDATA%\Dexo\bin`. Open PowerShell in that folder and run `./dxo.exe version` and `./dxo.exe ui`. Add the folder to your user `PATH` if you want to run `dxo` from any terminal. Keep all three `.exe` files together.

After loading the included Chrome or Edge unpacked extension and finding its ID, register the native host:

```powershell
.\dexo-host-install.exe -host "$PWD\dexo-native-host.exe" -chrome-id CHROME_EXTENSION_ID
.\dexo-host-install.exe -host "$PWD\dexo-native-host.exe" -edge-id EDGE_EXTENSION_ID
.\dexo-host-install.exe -host "$PWD\dexo-native-host.exe" -firefox
```

Windows may warn that an unsigned early build is unrecognized. Verify its checksum and source before choosing to run it.

## Upgrade and remove

For an upgrade, stop the running Dexo service, replace the files in the same stable folder, and start `dxo` again. The service has no stop command yet; stop the `dxo serve` process through your operating system's process manager. Re-register browser hosts if the binary path changes. Jobs and the private API token live outside the installation folder in the per-user config directory (`DEXO_HOME` can override it).

To remove Dexo, stop `dxo serve`, then unregister the browser hosts **before** removing the installation folder:

```sh
./dexo-host-install -uninstall -chrome -edge -firefox
```

On Windows use `.\dexo-host-install.exe -uninstall -chrome -edge -firefox` in PowerShell. Select only the browsers you registered if you prefer. The command is safe to repeat: it removes only Dexo's matching per-user manifests. On Windows, it also removes a registry default value only if that value points to Dexo's expected manifest path; a different value is left in place and reported as an error.

After unregistering, remove the installation folder and any `PATH` entry or symlink you added. You may retain the Dexo config directory to keep job history and resumable partial data, or delete it if you want that data removed. The application still has no full system installer or uninstaller.
