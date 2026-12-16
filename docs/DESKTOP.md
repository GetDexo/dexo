# Desktop window

`dexo-desktop` is an optional launcher installed beside `dxo`. Run it from the extracted release or the per-user installation. It asks `dxo ui -window` to start or reuse Dexo's existing loopback service, then opens the same local UI in a Chrome, Edge, or Chromium app-style window when one is installed. The CLI, local UI, and browser extensions still control one Go job queue. If no supported app-window browser is found, it opens the default browser as a normal tab. `dxo ui` continues to open a normal tab.

The launcher is a portable Go executable included in the macOS, Linux, and Windows archives and copied by `dexo-install`. It needs no embedded browser runtime or proprietary build SDK. It does require an installed Chromium-family browser for the separate app-style window. It is not yet a native `.app`, Linux desktop entry, Windows Start Menu shortcut, or signed installer. On Windows, launching the portable executable from Explorer may briefly show a console window. Closing the app window does not stop the download service; use `dxo shutdown` when you want to stop it.

The local URL contains the service token in a fragment. Dexo's UI removes that fragment after loading. As with `dxo ui`, the token is passed to the browser process at launch, so run the launcher only on a computer account you trust. The service binds to `127.0.0.1` and checks the token on API calls.

## Native webview option later

An embedded webview could remove the installed-browser requirement and support platform icons and installer integration. [Wails](https://wails.io/faq/) uses WebView2 on Windows, WebKit on macOS, and WebKitGTK on Linux. Its [cross-platform build guide](https://wails.io/guides/build/cross-platform/) describes additional native toolchains and runtime packages. That is a larger packaging and test matrix than Dexo's current Go 1.23 portable archives. [WebView2 distribution](https://developer.microsoft.com/microsoft-edge/webview2/) also has runtime installation choices. A native webview should be considered with signed installers and per-platform UI testing, while continuing to call the same local service.
