# Browser handoff (early build)

The Chrome and Edge extension is in `extensions/chromium`; the Firefox extension is in `extensions/firefox`. The toolbar popup offers **Find media on this page**, which submits the current page as a queued `yt-dlp` site job, and a field to submit a pasted HTTP(S) link as a file job. Right-clicking a link and choosing **Download link with Dexo** also submits a file job. These actions remain available without enabling download-event handoff. There is no cookie reading or page scraping.

The popup shows the last 10 jobs submitted from that browser. **Refresh** asks the local Dexo service for each job's current state. This is a recent-submissions view, not the entire queue; use `dxo ps -a` or the desktop UI for the full queue. The extension stores those job IDs and URLs in browser-local extension storage. Its required permissions are `activeTab`, `contextMenus`, `nativeMessaging`, and `storage`; it does not request host-wide browsing access.

The popup follows the browser's light or dark appearance by default. Its **System / Light / Dark** appearance button cycles through those modes and stores an explicit choice in extension-local storage. Chrome, Edge, and Firefox use the matching light or dark toolbar icon when the popup opens; an explicit choice is also restored when the extension starts. In System mode, a closed popup cannot observe later operating-system appearance changes, so reopen it to refresh the toolbar icon. The fonts are bundled with the extension, so the popup does not request font files from a third-party service. The action icons and sharp editorial styling use the same visual tokens as the Dexo website.

## Optional new-download handoff

The popup switch **Send new browser downloads to Dexo** is off by default. Enabling it requests the optional `downloads` permission from the browser. Once enabled, the extension observes new download events and sends eligible HTTP(S) URLs to the native host. It does not send cookies, request headers, file contents, or download history. Private-window downloads, downloads started by another extension, and URLs with embedded credentials are skipped. Browser danger flags other than `safe` are skipped.

The browser download is canceled **only after** the native host confirms a queued or running Dexo job with an ID. If the native host is unavailable or rejects the URL, the browser download continues. A fast browser download can finish while Dexo is queueing; in that race, both copies may exist and the badge reports the duplicate. A cancellation error can also leave both copies. Turning the switch off stops handoff and removes the optional permission. The browser's security checks for its own downloads may not apply to the separate Dexo transfer; keep the switch off if you want the browser to handle downloads normally.

## Verify the handoff

Run `go test ./internal/bridge` to exercise length-prefixed native messages through enqueue, status, and rejected service responses. Run `node --test extensions/test_handoff.cjs` to check the Chrome/Edge and Firefox background handlers, including that a missing native host, an error response, or a malformed success reply leaves the browser download running. These are automated protocol and browser-API mock tests.

Run `node extensions/firefox_integration_smoke.cjs` for a repeatable Firefox-background and popup integration check. It evaluates the shipped Firefox scripts with a minimal browser API and DOM harness, builds the real native host and CLI, starts an isolated Dexo service and local HTTP fixture, then confirms context-menu, opt-in download-event, and popup submissions produce completed file jobs. It checks that cancellation follows a confirmed queue response, a missing host leaves the browser download running, and popup Refresh shows the completed job. This runs in Linux CI without an installed browser. It does **not** prove Firefox extension installation, permission prompts, or native messaging registration in a real Firefox profile. The test refuses to run when Dexo's local service port is already in use and writes only to a temporary home.

For an automated installed Firefox check, install Firefox and [geckodriver](https://github.com/mozilla/geckodriver/releases), provide Node 24+ and Go, then run `FIREFOX_BINARY=/absolute/path/to/firefox GECKODRIVER=/absolute/path/to/geckodriver node scripts/firefox_live_smoke.mjs`. It builds temporary Dexo binaries, registers the native host under a disposable home, packages and temporarily installs the Firefox XPI through WebDriver, submits a local fixture URL from the real extension popup, and verifies that the shared Dexo queue completed the job and wrote the expected file bytes. It requires local port 39009 to be free and does not use a normal Firefox profile or browser account. On macOS 27, the script sets `CFFIXED_USER_HOME` to the disposable home to avoid the [Firefox profile startup failure](https://bugzilla.mozilla.org/show_bug.cgi?id=2060476) seen with direct executable launch. The temporary install does not test Mozilla signing or store publication.

Add `--capture-store-asset` to the same command to save a 1280×800 screenshot of the real popup with its completed local test job to `store/assets/firefox-extension-popup-1280x800.png`. The script checks the screenshot dimensions and replaces that one asset only after the live handoff succeeds. Review it before uploading to AMO.

For a manual installed Firefox check, use a **disposable Firefox profile** and load `extensions/firefox/manifest.json` via `about:debugging` → **This Firefox** → **Load Temporary Add-on**. [Mozilla documents this temporary development install](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/Your_first_WebExtension); permanent distribution still requires signing. Build `dxo`, `dexo-native-host`, and `dexo-host-install` as below, then register the host with `dexo-host-install -host /absolute/path/to/dexo-native-host -firefox` under the same disposable `HOME` used to launch Firefox. Start `dxo serve` with the same `DEXO_HOME`. In the extension popup, submit a URL served by a local HTTP fixture, wait for the recent job to show `completed` after **Refresh**, and verify the file bytes under that temporary home's `Downloads` directory.

For a live Chromium smoke, provide a [Chrome for Testing](https://googlechromelabs.github.io/chrome-for-testing/) executable, Node 24+, and Go, then run `CHROME_FOR_TESTING=/absolute/path/to/chrome node scripts/chromium_live_smoke.mjs`. The script builds temporary Dexo binaries and starts an isolated Dexo service and local HTTP fixture. In a temporary Chrome profile, it checks that the service worker and popup load, an explicit submission reports a missing native host, and the queue stays empty. It then registers the host only under a temporary home and profile, submits the fixture link from the popup, and verifies the completed job, downloaded file contents, and refreshed popup status. Finally, it enables browser-download handoff in the popup, clicks a link on a real local page, and verifies that Dexo queues and completes the file while Chrome marks its own download `USER_CANCELED`. The local server holds Chrome's response in progress so the cancellation can be observed. Headless Chrome cannot answer the optional permission prompt, so the smoke uses a disposable copy of the extension with `downloads` granted at install; it still exercises the popup opt-in and unchanged background handoff code, but not the permission prompt. The script checks common real host locations and stops if one exists; it also requires local port 39009 to be free. It uses no browser store account, npm package, secrets, or user profile. It remains optional and does not download a browser in CI. Chrome for Testing is used because the unpacked-extension command-line flag was [removed from standard Chrome](https://developer.chrome.com/blog/extension-news-june-2025).

To run the same native-host, popup, and download-event smoke in Microsoft Edge, set `EDGE_BINARY` instead: `EDGE_BINARY='/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge' node scripts/chromium_live_smoke.mjs` on macOS, or use the absolute Edge executable path on Linux. Set only one browser variable. This mode registers the **Edge** native messaging host under a disposable home and profile, then verifies the same local file and optional browser-download handoff. It refuses a pre-existing Dexo host registration in the real user profile and requires port 39009 to be free. Do not use screenshot capture flags in Edge mode; they produce Chrome listing assets only.

The Edge mode passed on macOS arm64 with Microsoft Edge 159.0.4402.55 on 2026-12-16. The browser loaded Dexo, surfaced a missing host, then queued and completed a local file through the registered native host; popup Refresh showed completion. With opt-in download handoff enabled, Edge canceled its own download after Dexo accepted and completed the file. The run used a temporary home and profile with an Edge app extracted into `/private/tmp` from the [official Microsoft Edge release catalog](https://edgeupdates.microsoft.com/api/products?view=enterprise). The downloaded macOS universal package's SHA-256 was `69eacea288d49d56826a486b33dfeaed2619f194481440e1b44f4e2de59ac667`, matching the catalog. This verifies runtime handoff with an official Edge build; it does not verify a system installation, browser store installation, permission prompt, or macOS signature/Gatekeeper behavior. Signature checks of the extracted app and an already installed Firefox app both failed on this host, so that check is inconclusive here.

For a real browser smoke, load the unpacked extension in a separate test profile, register its actual extension ID with `dexo-host-install`, then enable **Send new browser downloads to Dexo** in the popup. Download a controlled HTTP(S) test file large enough to observe the transition: Dexo should show a queued file job before the browser copy is canceled. With the Dexo host unavailable, repeat the download and confirm the browser copy continues. Check the extension badge and recent-job view. A fast completion can create two copies, as described above.

## Package extensions

The latest public release also attaches versioned unsigned [Chrome ZIP](https://github.com/GetDexo/dexo/releases/latest/download/dexo-chrome.zip), [Edge ZIP](https://github.com/GetDexo/dexo/releases/latest/download/dexo-edge.zip), and [Firefox XPI](https://github.com/GetDexo/dexo/releases/latest/download/dexo-firefox.xpi) packages. Unzip the Chrome or Edge archive and load its folder as an unpacked extension. Load the Firefox XPI temporarily through `about:debugging`. These packages are for development and local testing; they have not been signed or published by browser stores.

Run `python3 scripts/package_extensions.py` to create deterministic unsigned `dist/extensions/dexo-chrome.zip`, `dexo-edge.zip`, and `dexo-firefox.xpi`. Run `python3 -m unittest discover -s scripts -p 'test_package_extensions.py'` to check archive contents. The Chrome and Edge archives contain the same Chromium source. These are upload/development artifacts, not signed store releases; Firefox store distribution requires Mozilla signing. The browser store ID must be registered with the native host after publication.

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

The context-menu action sets an **OK** or **ERR** badge and a hover title. Popup submissions show their result in the popup. Safari needs a containing macOS app and Safari Web Extension packaging.

Native messaging references: [Chrome](https://developer.chrome.com/docs/extensions/develop/concepts/native-messaging), [Edge](https://learn.microsoft.com/en-us/microsoft-edge/extensions/developer-guide/native-messaging), [Firefox](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/Native_messaging). Firefox uses background scripts because it does not yet support MV3 `background.service_worker` ([MDN](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/manifest.json/background)).
