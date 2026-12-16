# Safari handoff development

The `safari/` directory contains a macOS app and Safari Web Extension project. The extension offers the same explicit actions as Dexo's Chrome, Edge, and Firefox packages: click its toolbar button to submit the current page URL, or right-click a link and choose **Download link with Dexo**. It requests `activeTab`, `contextMenus`, and `nativeMessaging` permissions. It does not read cookies or intercept downloads.

Safari routes `browser.runtime.sendNativeMessage` to a `SafariWebExtensionHandler` inside the containing app, rather than to a standalone stdio host. The app starts the bundled `dxo` CLI and copies the local service token plus the user's Downloads path into an App Group container. The sandboxed handler reads that configuration and calls Dexo's authenticated loopback API. The service is started when the containing app opens; if it later stops, open the app and choose **Reconnect**. This initial design targets macOS only and assumes Dexo's default config directory.

## Build with Xcode

The generated `safari/DexoSafari.xcodeproj` is committed alongside its XcodeGen source `safari/project.yml`. A full Xcode installation and Go 1.23+ are required to build the app. The project build phase bundles `dxo` into the app. To regenerate the project after changing `project.yml`, run `cd safari && xcodegen generate` from the repository root.

Before signing, configure your Apple Developer team in Xcode and register the `group.net.getdexo.safari` App Group for **both** targets. Bundle IDs are `net.getdexo.DexoSafari` and `net.getdexo.DexoSafariExtension`; change them if your team cannot register them, and update the extension ID constant in `App/DexoSafariApp.swift` if needed.

```sh
xcodebuild -project safari/DexoSafari.xcodeproj -scheme DexoSafari -configuration Debug build
```

Run the containing app once, then enable **Dexo Download Manager** under Safari Settings → Extensions. On first launch, the app displays whether it connected to Dexo. A failed connection can be retried with **Reconnect**. Published distribution will require signing, installer packaging, and browser testing on supported macOS releases.

## Current boundaries

- The Safari app has not been compiled or installed in Safari here because this environment has Apple Command Line Tools but no full Xcode installation. The project was generated with XcodeGen; Swift source typechecks with the available SDK, and the project, plist, JSON, and JavaScript files pass syntax validation.
- The app needs its App Group entitlement and a valid team configuration for shared token access. Its containing app is intentionally unsandboxed so it can start the local `dxo` service and read its token; this distribution approach needs review before any Mac App Store submission.
- The extension currently submits ordinary HTTP and HTTPS URLs only. A media page URL can yield HTML until yt-dlp site jobs are in the shared queue.
- The containing app refreshes its App Group configuration when opened or reconnected. Automatic launch at login and a token rotation notification are later lifecycle work.

Apple references: [Safari extension packaging](https://developer.apple.com/documentation/safariservices/packaging-a-web-extension-for-safari), [native messaging and App Groups](https://developer.apple.com/documentation/safariservices/messaging-between-the-app-and-javascript-in-a-safari-web-extension), [running the containing app](https://developer.apple.com/documentation/safariservices/running-your-safari-web-extension).
