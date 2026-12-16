# Browser handoff (early build)

The Chrome and Edge extension is in `extensions/chromium`; the Firefox extension is in `extensions/firefox`. Clicking the toolbar action **Find media on this page with Dexo** submits the current page as a queued `yt-dlp` site job. Right-clicking a link and choosing **Download link with Dexo** submits that link as a normal HTTP file job. Both actions are explicit. There is no automatic interception, cookie reading, or page scraping.

## Build the native host

Build `dxo` and `dexo-native-host` into the same stable installation directory. The host starts the local Dexo service through its sibling `dxo` binary if the service is not already running.

```sh
mkdir -p dist
go build -o ./dist/dxo ./cmd/dxo
go build -o ./dist/dexo-native-host ./cmd/dexo-native-host
go build -o ./dist/dexo-host-install ./cmd/dexo-host-install
```

Use a permanent installation path before registering the host. The browser's manifest stores the absolute path to `dexo-native-host`.

## Load and register a development extension

1. Load `extensions/chromium` unpacked in `chrome://extensions` or `edge://extensions`. For Firefox, load `extensions/firefox` temporarily in `about:debugging`.
2. Copy the extension ID shown in Chrome or Edge. Firefox uses the fixed ID `bridge@getdexo.net`.
3. Register the host for each browser you are testing. For example:

```sh
./dist/dexo-host-install -host "$PWD/dist/dexo-native-host" -chrome-id CHROME_EXTENSION_ID
./dist/dexo-host-install -host "$PWD/dist/dexo-native-host" -edge-id EDGE_EXTENSION_ID
./dist/dexo-host-install -host "$PWD/dist/dexo-native-host" -firefox
```

The installer writes a per-user native messaging manifest. Chrome and Edge manifests authorize only the provided extension ID; Firefox authorizes only `bridge@getdexo.net`. Restart the browser after registration. Published browser store IDs can differ from unpacked IDs, so rerun the installer with the published IDs before release. The desktop installer should perform this registration automatically.

To unregister the host, run `./dist/dexo-host-install -uninstall -chrome -edge -firefox` (or the `.exe` equivalent on Windows) before deleting the binaries. You can select individual browsers. Uninstall verifies that each manifest belongs to Dexo and, on Windows, that the registry value still points to that manifest. Missing registrations are skipped, so repeating the command is safe. Restart the browser afterward.

File downloads go to the user's `Downloads` directory with a unique Dexo suffix in the filename. Site jobs use the same directory and require `yt-dlp` installed on `PATH`; some formats need FFmpeg. The bridge checks for `yt-dlp` before queueing a site job and shows an error if it is missing. A site job may still fail if the page is unsupported or the site changes; inspect its job in Dexo for the error. The bridge accepts only plain HTTP and HTTPS URLs and sends no cookies or authentication headers.

The badge shows **OK** when a job is queued or **ERR** when submission fails. Hover over the toolbar action for details. Safari needs a containing macOS app and Safari Web Extension packaging.

Native messaging references: [Chrome](https://developer.chrome.com/docs/extensions/develop/concepts/native-messaging), [Edge](https://learn.microsoft.com/en-us/microsoft-edge/extensions/developer-guide/native-messaging), [Firefox](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/Native_messaging). Firefox uses background scripts because it does not yet support MV3 `background.service_worker` ([MDN](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/manifest.json/background)).
