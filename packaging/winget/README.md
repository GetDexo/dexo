# WinGet submission

The three-file manifest under `manifests/g/GetDexo/Dexo/0.2.34/` targets the published x64 per-user NSIS installer. It is **prepared for submission**, not yet available from the WinGet community catalog. ARM64 Windows currently uses the portable ZIP or Scoop manifest.

Before submitting a version to `microsoft/winget-pkgs`, download its installer and `INSTALLER_SHA256SUMS`, run `python3 scripts/verify_windows_package_manifests.py --version v0.2.34 --release-dir /path/to/release`, and validate the manifest on Windows with `winget validate --manifest packaging/winget/manifests/g/GetDexo/Dexo/0.2.34`. Test a silent install, upgrade, and uninstall on a disposable Windows user account. Submit only the three manifest files for one version in the community repository PR. Wait for the repository's validation and moderation before advertising `winget install GetDexo.Dexo` on the website.

The installer is currently unsigned. Its registry entry reports `v0.2.34`, which the manifest declares in `AppsAndFeaturesEntries` so upgrades can match the displayed version. The Dexo CLI, UI, and local queue are the same installation.
