# Safari handoff development

The `safari/` directory contains a macOS app and Safari Web Extension project. The toolbar popup offers **Find media on this page** for a queued site job and a field to paste an HTTP(S) file URL. Right-clicking a link and choosing **Download link with Dexo** also submits a file job. All actions are explicit. It requests `activeTab`, `contextMenus`, `nativeMessaging`, and `storage` permissions. It does not read cookies or intercept downloads.

The popup shows the last 10 jobs submitted from Safari and refreshes their states through the containing app's native messaging handler. These jobs are stored in browser-local extension storage. This is not the full Dexo queue; use `dxo ps -a` or the desktop UI for that. Safari's extension storage and native messaging APIs need an installed, enabled, signed containing app to work; source-level checks do not establish that runtime behavior.

Safari routes `browser.runtime.sendNativeMessage` to a `SafariWebExtensionHandler` inside the containing app, rather than to a standalone stdio host. The app starts the bundled `dxo` CLI and copies the local service token plus the user's Downloads path into an App Group container. The sandboxed handler reads that configuration and calls Dexo's authenticated loopback API for file jobs, site jobs, and job status. The app bounds its startup check to 15 seconds; the handler bounds each API request to 10 seconds and accepts a queued job only after Dexo returns a valid job ID and state. The service is started when the containing app opens; if it later stops or its token changes, open the app and choose **Reconnect**. Authorization errors in the extension point to this action. This initial design targets macOS only and assumes Dexo's default config directory. Site jobs require `yt-dlp` on the service's `PATH`; missing or unsupported extractors fail in the Dexo queue.

## Build with Xcode

The generated `safari/DexoSafari.xcodeproj` is committed alongside its XcodeGen source `safari/project.yml`. A full Xcode installation and Go 1.23+ are required to build the app. The project build phase bundles `dxo` into the app. To regenerate the project after changing `project.yml`, run `cd safari && xcodegen generate` from the repository root.

Before signing, configure your Apple Developer team in Xcode and register the `group.net.getdexo.safari` App Group for **both** targets. Bundle IDs are `net.getdexo.DexoSafari` and `net.getdexo.DexoSafariExtension`; change them if your team cannot register them, and update the extension ID constant in `App/DexoSafariApp.swift` if needed.

```sh
xcodebuild -project safari/DexoSafari.xcodeproj -scheme DexoSafari -configuration Debug build
```

For source-level checks without full Xcode, run `node --test safari/tests/*.test.cjs`, `node --check safari/Extension/Resources/background.js`, `node --check safari/Extension/Resources/popup.js`, and the Swift protocol checks below. Set `CLANG_MODULE_CACHE_PATH` and `SWIFT_MODULE_CACHE_PATH` to writable directories if your shell cannot write the default compiler caches.

```sh
swiftc -parse-as-library safari/Extension/SafariWebExtensionHandler.swift safari/tests/BridgeProtocolTests.swift -o /tmp/dexo-safari-bridge-tests
/tmp/dexo-safari-bridge-tests
swiftc -parse-as-library -typecheck safari/App/DexoSafariApp.swift
```

Run the containing app once, then enable **Dexo Download Manager** under Safari Settings → Extensions. On first launch, the app displays whether it connected to Dexo. A failed connection can be retried with **Reconnect**. Published distribution will require signing, installer packaging, and browser testing on supported macOS releases.

## Current boundaries

- CI has completed an unsigned Xcode build, but this local environment has Apple Command Line Tools rather than full Xcode. The app has not been signed, installed, or smoke-tested inside Safari. The project is generated with XcodeGen; local source checks can validate Swift, JSON, and JavaScript behavior.
- The app needs its App Group entitlement and a valid team configuration for shared token access. Its containing app is intentionally unsandboxed so it can start the local `dxo` service and read its token; this distribution approach needs review before any Mac App Store submission.
- The extension and containing app now include source-controlled icon assets. This does not make the app App Store ready: Apple requires Mac App Store apps to be sandboxed, so the unsandboxed containing app and its token/service startup model need redesign before App Store Connect submission. See [browser marketplace checklist](../store/README.md).
- Media page submission uses the shared queue's `site` job type. Supported sites and formats depend on the installed `yt-dlp` and FFmpeg versions.
- The containing app refreshes its App Group configuration when opened or reconnected. Automatic launch at login and a token rotation notification are later lifecycle work.

Apple references: [Safari extension packaging](https://developer.apple.com/documentation/safariservices/packaging-a-web-extension-for-safari), [native messaging and App Groups](https://developer.apple.com/documentation/safariservices/messaging-between-the-app-and-javascript-in-a-safari-web-extension), [running the containing app](https://developer.apple.com/documentation/safariservices/running-your-safari-web-extension).
