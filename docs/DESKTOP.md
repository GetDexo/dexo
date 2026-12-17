# Desktop window

`dexo-desktop` is an optional launcher installed beside `dxo`. Run it from the extracted release or the per-user installation. It asks `dxo ui -window` to start or reuse Dexo's existing loopback service, then opens the same local UI in a Chrome, Edge, or Chromium app-style window when one is installed. The CLI, local UI, and browser extensions still control one Go job queue. If no supported app-window browser is found, it opens the default browser as a normal tab. `dxo ui` continues to open a normal tab.

The launcher is a portable Go executable included in the macOS, Linux, and Windows archives and copied by `dexo-install`. It needs no embedded browser runtime or proprietary build SDK. It does require an installed Chromium-family browser for the separate app-style window. `dexo-install install -desktop` creates a per-user macOS app wrapper, Linux desktop entry, or Windows Start Menu shortcut with the light-theme Dexo icon. The installer upgrades matching older iconless macOS and Windows launchers and still rejects modified or foreign launchers. The macOS wrapper is unsigned. A signed installer is pending. On Windows, launching the portable executable from Explorer may briefly show a console window. Closing the app window does not stop the download service; use `dxo shutdown` when you want to stop it.

The launch URL contains a one-minute, one-time code in its fragment rather than the persistent service token. The UI removes the fragment and exchanges the code with the loopback service, then keeps the token in browser session storage for reloads. The service binds to `127.0.0.1`, checks the API token on ordinary calls, and requires the UI origin for code exchange.

The Queue shows the newest 100 jobs first. Use **Older jobs** and **Newer jobs** to move through additional 100-job pages; category and finished-job filters apply to the full queue and return to the newest page when changed. Each page keeps the rendered job cards bounded while the CLI and authenticated API can still list the full history.

Drag an HTTP(S) link onto **New download** to fill the URL field, or a magnet link to select Torrent. Dropping multiple HTTP(S) links fills **Add multiple files**. Dexo never starts a job from a drop alone: review the download type, destination, and existing form settings, then select Add. Local file drops are rejected; enter a `.torrent` file path in the Torrent form instead. The [rendered Chrome smoke](https://github.com/GetDexo/dexo/actions/runs/49952578393) checked these flows on Windows, macOS, and Linux without creating a job before submission.

## Live UI control smoke

From the repository root, with Go, Node 24+, and [Chrome for Testing](https://googlechromelabs.github.io/chrome-for-testing/) installed, run:

```sh
CHROME_FOR_TESTING=/absolute/path/to/chrome node scripts/desktop_ui_live_smoke.mjs
```

The opt-in smoke refuses to run if another Dexo service occupies `127.0.0.1:39009`. It builds a disposable `dxo`, starts it with a temporary `DEXO_HOME`, and opens the real UI in a temporary headless Chrome profile. It exchanges a one-time launch code, checks that the update button waits for a click and renders a controlled release response, submits a paced local HTTP file through the rendered form, clicks the rendered Pause and Resume buttons while the transfer is in flight, then checks the completed job and exact output bytes. The update response is local to the test; it does not claim GitHub availability. It shuts down its service and removes its temporary files; it does not use a normal browser profile or Dexo installation. This exercises the Chrome-rendered local UI on the host where it runs, not a signed desktop launcher or browser extension.

On 2026-12-16 the smoke passed on macOS arm64 with Chrome for Testing and a 2,097,152-byte fixture. The [hosted Windows, macOS, and Linux run](https://github.com/GetDexo/dexo/actions/runs/49865670592) then passed the same rendered add, pause, resume, and exact-byte checks on all three systems. Installed desktop packaging remains a separate release gate.

The update-button version of the smoke passed locally on macOS arm64 using a disposable installed-Chrome profile and the browser's mock-keychain flag. The [hosted run](https://github.com/GetDexo/dexo/actions/runs/49924695308) passed on Windows, macOS, and Linux, checking the opt-in update result, rendered controls, and exact output bytes.

Maintainers can run the same check on hosted Windows, macOS, and Linux through
the manual [Desktop UI live smoke](../.github/workflows/desktop-ui-live-smoke.yml)
workflow. It downloads the current Stable Chrome for Testing archive from
Google's official availability JSON, installs Node 24 and Go, and runs the
isolated fixture. Hosted Ubuntu disables Chrome's user-namespace sandbox, so
the workflow explicitly allows `--no-sandbox` only for this disposable Linux
smoke browser. This checks rendered controls on each host, not the signed
desktop launcher or browser-extension handoff.

## Native webview option later

An embedded webview could remove the installed-browser requirement and support platform icons and installer integration. [Wails](https://wails.io/faq/) uses WebView2 on Windows, WebKit on macOS, and WebKitGTK on Linux. Its [cross-platform build guide](https://wails.io/guides/build/cross-platform/) describes additional native toolchains and runtime packages. That is a larger packaging and test matrix than Dexo's current Go 1.23 portable archives. [WebView2 distribution](https://developer.microsoft.com/microsoft-edge/webview2/) also has runtime installation choices. A native webview should be considered with signed installers and per-platform UI testing, while continuing to call the same local service.
