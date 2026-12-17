# Homebrew installation (macOS and Linux)

This repository contains a version-pinned Homebrew formula for the public
v0.2.31 release. It selects the macOS/Linux ARM64 or AMD64 archive for your
machine and verifies its SHA-256 before installing. The Dexo repository can
serve as a Homebrew tap; this is **not** a Homebrew/core formula.

```sh
brew tap GetDexo/dexo https://github.com/GetDexo/dexo.git
brew trust --formula GetDexo/dexo/dexo
brew install GetDexo/dexo/dexo
dxo doctor
dxo ui
```

The formula installs `dxo`, `dexo-desktop`, `dexo-native-host`, and
`dexo-host-install` side by side, plus documentation and license notices under
Homebrew's package share. `dexo-desktop` opens the same UI when a supported
browser is installed. Site and audio extraction require separate `yt-dlp`
and FFmpeg installations. Nothing starts automatically or registers a
browser host during `brew install`.

After loading the browser extension, use its **actual** Chrome or Edge ID:

```sh
dexo-host-install -host "$(brew --prefix dexo)/bin/dexo-native-host" -chrome-id CHROME_EXTENSION_ID
dexo-host-install -host "$(brew --prefix dexo)/bin/dexo-native-host" -edge-id EDGE_EXTENSION_ID
dexo-host-install -host "$(brew --prefix dexo)/bin/dexo-native-host" -firefox
```

Only run the line for each browser you use. Restart the browser after
registration. For Firefox, a permanent installation needs Mozilla signing;
the release XPI is a developer artifact. `brew --prefix dexo` points to
Homebrew's stable `opt` symlink, so the host path survives formula upgrades.

Use `brew update && brew upgrade GetDexo/dexo/dexo` when a newer formula is
committed to the Dexo repository. The formula remains pinned to v0.2.31
until updated; Homebrew does not automatically follow GitHub releases. Do not run
the bundled `dexo-install` helper against a Homebrew-managed copy. Dexo's
`dxo update install` also manages helper installations, not a Homebrew keg;
use Homebrew for package updates instead.

Before uninstalling, stop Dexo and remove only the browser registrations you
created:

```sh
dxo shutdown
dexo-host-install -uninstall -chrome -edge -firefox
brew uninstall GetDexo/dexo/dexo
```

Omit browser flags you did not register. The host tool refuses to remove a
foreign registration. User download history and partial files live outside
the Homebrew keg and remain after `brew uninstall`.

The release archive hash checks consistency with the published GitHub assets;
it is not a publisher signature. These early macOS/Linux archives are unsigned.

Maintainers can run the opt-in **Public Linux Homebrew install smoke** GitHub
Actions workflow after changing the formula. It installs the pinned public
release on a disposable Ubuntu runner, checks the CLI and native host binaries,
and uninstalls without modifying a user's machine.

For the next release, download its six portable archives and `SHA256SUMS` into
one directory, then run:

```sh
python3 scripts/update_package_manifests.py --version vX.Y.Z --release-dir /path/to/release
```

The command checks the bytes against
`SHA256SUMS`, validates each archive's required contents, and refreshes both
this formula and the Scoop manifest. Review and commit both changes together.
