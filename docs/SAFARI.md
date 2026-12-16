# Safari handoff development

The `safari/` directory contains a macOS app and Safari Web Extension project. The toolbar popup offers **Find media on this page** for a queued site job and a field to paste an HTTP(S) file URL. Right-clicking a link and choosing **Download link with Dexo** also submits a file job. All actions are explicit. It requests `activeTab`, `contextMenus`, `nativeMessaging`, and `storage` permissions. It does not read cookies or intercept downloads.

The popup shows the last 10 jobs submitted from Safari and refreshes their states through the containing app's native messaging handler. It shares the Dexo website's editorial light and dark themes, with a System/Light/Dark preference stored in browser-local extension storage alongside recent jobs. This is not the full Dexo queue; use `dxo ps -a` or the desktop UI for that. Safari's extension storage and native messaging APIs need an installed and enabled containing app; production distribution requires signing, while unsigned developer testing needs Safari's explicit setting. Source-level checks do not establish that runtime behavior.

Safari routes `browser.runtime.sendNativeMessage` to a `SafariWebExtensionHandler` inside the containing app, rather than to a standalone stdio host. The containing app and extension are sandboxed. The app cannot read Dexo's token file or start its service automatically: install Dexo separately, run `dxo ui` (or `dxo serve`) to start the local service, then use **Choose token file…** in Dexo for Safari to select the `token` file from Dexo's configuration directory. The app reads only that user-selected file, verifies the token against the local service, and writes the token plus Downloads path into its App Group container for the extension. It does not persist the selected token-file path or bundle a CLI. The extension handler reads the App Group configuration and calls Dexo's authenticated loopback API for file jobs, site jobs, and job status. Its requests time out after 10 seconds and require a valid job confirmation. **Reconnect** rechecks a previously saved token; after token rotation, select the new token file. Site jobs require `yt-dlp` on the separately running service's `PATH`; missing or unsupported extractors fail in the Dexo queue.

## Build with Xcode

The generated `safari/DexoSafari.xcodeproj` is committed alongside its XcodeGen source `safari/project.yml`. A full Xcode installation is required to build the app. Install Dexo independently; the Safari app does not ship or execute `dxo`. To regenerate the project after changing `project.yml`, run `cd safari && xcodegen generate` from the repository root.

Before signing, configure your Apple Developer team in Xcode and register the `group.net.getdexo.safari` App Group for **both** targets. Bundle IDs are `net.getdexo.DexoSafari` and `net.getdexo.DexoSafariExtension`; change them if your team cannot register them, and update the extension ID constant in `App/DexoSafariApp.swift` if needed. For each signed release, set `safari/Extension/Resources/manifest.json`'s `version` to the same value as Xcode's `MARKETING_VERSION` **before** archiving. Changing a signed bundle afterward invalidates its signature; `verify_safari_signed.py` rejects mismatched versions.

```sh
xcodebuild -project safari/DexoSafari.xcodeproj -scheme DexoSafari -configuration Debug build
```

For an unsigned build that does not use your Xcode DerivedData directory, run `DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer xcodebuild -project safari/DexoSafari.xcodeproj -scheme DexoSafari -configuration Debug -sdk macosx CODE_SIGNING_ALLOWED=NO -derivedDataPath /tmp/dexo-safari-derived build`. This compiles the containing app and extension, but does not establish that Safari can install or run them.

For a versioned, unsigned **developer package**, run `scripts/package_safari_dev.sh v0.2.14` from the repository root (or pass an output directory as its second argument). The script makes a universal Release Xcode archive with one installable app and its embedded extension, aligns the bundled Web Extension manifest version, checks the containing app's and extension's bundle IDs, versions, executable files, and web resources, then writes `dist/safari/dexo-safari-v0.2.14-unsigned-dev.zip` with a SHA-256 digest. Extract the ZIP and copy `DexoSafari.app` into `~/Applications` for a local development attempt. In Safari 17 or later, enable **Allow unsigned extensions** in Safari Settings → Developer, then enable Dexo under Settings → Extensions. [Apple notes](https://developer.apple.com/documentation/safariservices/running-your-safari-web-extension) that the unsigned-extension permission resets when Safari quits. An archive check does not prove that the sandboxed App Group bridge works without a developer identity; verify token selection, native messaging, and a completed queue job in Safari before treating this as usable. Do not publish this unsigned ZIP as an end-user release.

## Check a signed archive

Once an Apple Developer team has registered both bundle IDs and the `group.net.getdexo.safari` App Group, enable signing and create a Release archive in Xcode. Point the verifier at the app inside that archive, passing the expected release version and your public ten-character Team ID:

```sh
python3 scripts/verify_safari_signed.py \
  /path/to/DexoSafari.xcarchive/Products/Applications/DexoSafari.app \
  --version v0.2.14 --team-id ABCDE12345
```

The verifier reads the **built artifact**, not the source entitlement files. It checks both bundle IDs and matching versions, the embedded Web Extension manifest version and resources, the local-network exception, universal arm64/x86_64 executables, the Safari extension point, both cryptographic signatures and signing team IDs, the signed sandbox/network/App Group entitlements, the app's user-selected-file entitlement, and the absence of a development debug entitlement. It does not sign anything, request a signing identity, or read a private key. Change `--app-id`, `--extension-id`, and `--group` if your registered identifiers differ from the project defaults, and update the Xcode project and Safari app's extension identifier consistently. A passing result checks artifact integrity and configuration only; it does not prove App Store acceptance, notarization, Safari runtime handoff, or that the app is ready for general distribution. Submit through App Store Connect or sign and notarize a Developer ID build only after those separate checks.

For source-level checks without full Xcode, run `node --test safari/tests/*.test.cjs`, `node --check safari/Extension/Resources/background.js`, `node --check safari/Extension/Resources/popup.js`, and the Swift protocol checks below. Set `CLANG_MODULE_CACHE_PATH` and `SWIFT_MODULE_CACHE_PATH` to writable directories if your shell cannot write the default compiler caches.

```sh
swiftc -parse-as-library safari/Extension/SafariWebExtensionHandler.swift safari/tests/BridgeProtocolTests.swift -o /tmp/dexo-safari-bridge-tests
/tmp/dexo-safari-bridge-tests
swiftc -parse-as-library -typecheck safari/App/DexoSafariApp.swift
```

Run `dxo ui` to start Dexo, open the containing app, choose Dexo's `token` file (usually `~/Library/Application Support/dexo/token`), then enable **Dexo Download Manager** under Safari Settings → Extensions. With a custom `DEXO_HOME`, choose its `token` file instead. The app checks the service before saving the token in the App Group. A stopped service can be restarted separately and checked with **Reconnect**. Published distribution still requires Apple signing and browser testing on supported macOS releases.

## Current boundaries

- CI and a local Xcode 27.3 build have compiled the unsigned containing app and extension. `scripts/package_safari_dev.sh v0.2.14` also archived and unpacked a universal Release app with one installable product and a matching extension manifest version. The local Swift bridge protocol checks pass. The app has not been signed, installed, or smoke-tested inside Safari. The project is generated with XcodeGen; source checks validate Swift, JSON, and JavaScript behavior. The current local keychain has zero valid code-signing identities. An attempted ad-hoc signed Xcode build failed because both targets require provisioning profiles; an Apple developer team, profiles, and real Safari runtime verification remain necessary for distribution.
- The app and extension now declare App Sandbox, outgoing-network, and App Group entitlements. Only the app declares user-selected read-only file access for `NSOpenPanel`. The app has no broad home-folder or Downloads entitlement and does not run a bundled executable. Its loopback request uses a local-network ATS exception. The separately installed Dexo service must be started by the user.
- The extension and containing app have source-controlled icon assets. This does not make the app App Store ready: obtain a matching Apple Developer team/App Group and signing profiles, build and run the signed sandboxed app and extension, verify the selected Downloads path and App Group access on supported macOS releases, capture actual App Store screenshots, then submit for review. See [browser marketplace checklist](../store/README.md).
- Media page submission uses the shared queue's `site` job type. Supported sites and formats depend on the installed `yt-dlp` and FFmpeg versions.
- The containing app rechecks the saved App Group token when opened or reconnected. The user must choose the current token again after rotation. Automatic launch at login and a token rotation notification are later lifecycle work.

Apple references: [Safari extension packaging](https://developer.apple.com/documentation/safariservices/packaging-a-web-extension-for-safari), [native messaging and App Groups](https://developer.apple.com/documentation/safariservices/messaging-between-the-app-and-javascript-in-a-safari-web-extension), [App Sandbox configuration](https://developer.apple.com/documentation/xcode/configuring-the-macos-app-sandbox), [user-selected files](https://developer.apple.com/documentation/security/accessing-files-from-the-macos-app-sandbox), [local networking](https://developer.apple.com/documentation/bundleresources/information-property-list/nsapptransportsecurity/nsallowslocalnetworking).
