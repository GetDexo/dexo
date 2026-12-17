# Browser marketplace submission kit

These are draft listing fields for the **free, open source** Dexo extension. The
publisher must verify the privacy/support URLs and capture real screenshots
before submission. No store submission or signing has occurred.

## Shared listing copy

**Name:** Dexo Download Manager

**Short description:** Send a link or page to your local Dexo download queue.

**Full description (Chrome, Edge, Firefox):**

> Send a selected HTTP(S) or anonymous FTP(S) link to Dexo as a file download, or a magnet link
> as a torrent job. Paste either link into the toolbar popup, or queue the
> current page as a media job. You can also collect links from the current
> page, review them, and queue up to 50 selected links at a time. The popup
> shows the latest jobs submitted from this browser. Dexo runs locally on your computer;
> install the Dexo desktop app or CLI and its native messaging host first.
>
> Browser download handoff is optional and off by default. If you enable it,
> the extension asks for the Downloads permission and offers browser download
> URLs to Dexo. It cancels the browser copy only after Dexo confirms the job
> was queued. The extension does not read cookies, request headers, passwords,
> or full page contents. Page-link collection reads link URLs and labels only
> after you click Collect page links; it sends only the links you select.
> Site downloads depend on yt-dlp and supported sites.
>
> Dexo is free and open source under Apache-2.0. It has no account, analytics,
> advertising, or telemetry.

The first paragraph alone meets Edge's 250-character minimum description.
Avoid claims that any site can be downloaded or that Dexo bypasses site access
controls. Do not use Internet Download Manager or aria2 branding in listings.

**Category:** Productivity / Tools (use the closest option each store offers).

**Support:** `https://github.com/GetDexo/dexo/issues`. The repository and issue
tracker were verified public on 2026-12-16; check again before submission.

**Privacy policy:** `https://getdexo.net/privacy/` is the preferred URL. Its
static page includes the full text of [PRIVACY.md](../PRIVACY.md), generated
by `python3 scripts/sync_privacy_page.py`; CI rejects a stale copy. On
2026-12-16, the deployed URL returned HTTP 200 and exposed the full policy,
including local storage, browser handoff, network requests, and user controls.
The page was visually checked in dark and light modes. Recheck it when
submitting to a store. A public GitHub permalink to `PRIVACY.md` is a fallback.

**License:** Apache-2.0. **Price:** Free. Optional donations are outside the
extension and are not required for any listed functionality.

### Publisher dashboard fields

Use these answers as a starting point, then confirm the exact questions shown
by each dashboard before submission:

- **Single purpose:** Send an explicitly selected link or page URL, or a new
  browser download URL after opt-in, to the locally installed Dexo download
  manager.
- **Remote code:** No. The extension executes only scripts packaged in its
  ZIP/XPI; the native Dexo host is a separately installed local application.
- **Data use:** Disclose browsing activity because URLs are sent to the local
  native host and up to ten recent submitted URLs are stored in extension-local
  storage. The extension has no Dexo server, account, analytics, advertising,
  or data sale. Do not mark this as “no data collected” merely because the
  destination is local: Mozilla's policy counts native messaging as data
  transmission outside the add-on.
- **Required permissions:** `activeTab` accesses the current page after a
  popup action; `scripting` reads its link URLs and labels only when you click
  Collect page links; `contextMenus` offers the selected-link action;
  `nativeMessaging` sends selected URLs to the installed local host; `storage`
  remembers the opt-in switch, appearance choice, and recent submissions.
- **Optional `downloads` permission:** Observe only new downloads after the
  user enables handoff, and cancel the browser copy only when Dexo confirms
  that it accepted the URL. The switch can be turned off again.

For Edge, paste the full listing description above into the **Description**
field: Microsoft currently requires 250–10,000 characters there. The short
description is taken from the packaged manifest and is already present.
Chrome and Edge require these privacy answers to match the public policy.

## Privacy questionnaire and reviewer notes

- Disclose **page/link URLs** as browsing activity or web history: the user
  explicitly submits a URL to the local native Dexo service, or opts into
  browser download event handoff. The browser extension stores up to 10 recent
  submitted job URLs in extension-local storage for its popup.
- Dexo processes the URL locally to fetch a file or pass a site job to yt-dlp.
  Fetching a remote URL necessarily sends a request to that destination. The
  extension itself has no Dexo cloud account or analytics endpoint. No sale or
  advertising use of URL data.
- `activeTab`: obtain the current tab URL and temporary access to its links
  after the user clicks the popup. `scripting`: inspect current-page link URLs
  and labels only after Collect page links is clicked. `contextMenus`:
  explicit right-click link action. `nativeMessaging`: send only selected URLs
  to the installed local host. `storage`: opt-in setting and recent submissions. Optional `downloads`: only after the user enables automatic
  browser download handoff. No `cookies`, `webRequest`, or broad host access.
- Reviewer setup: install Dexo and the native host using
  [browser setup](../docs/BROWSER.md), open the popup, submit an HTTP(S) test
  link, and use `dxo ps -a` or the Dexo UI to inspect the queued job. For the
  optional Downloads flow, enable its toggle in the popup first and use a
  small, public test file. A failed native host connection leaves the browser
  download intact.

The public [v0.2.34 Chrome, Edge, and Firefox packages](https://github.com/GetDexo/dexo/releases/tag/v0.2.34) matched `EXTENSION_SHA256SUMS` after independent download and passed source-reproducibility store preflight. The release workflow also checked the current browser and UI scripts. Store signing, marketplace installation, and a fresh v0.2.34 installed-browser handoff remain unverified.

The public [v0.2.31 Chrome, Edge, and Firefox packages](https://github.com/GetDexo/dexo/releases/tag/v0.2.31) matched `EXTENSION_SHA256SUMS` after independent download and passed source-reproducibility store preflight. The exact public packages passed [Chrome/Edge native handoff and selected-link collection](https://github.com/GetDexo/dexo/actions/runs/50009720866), optional Downloads permission checks in [Chrome](https://github.com/GetDexo/dexo/actions/runs/50009735866), [Edge](https://github.com/GetDexo/dexo/actions/runs/50009741168), and [Firefox](https://github.com/GetDexo/dexo/actions/runs/50009725496), plus [Firefox first-run recovery](https://github.com/GetDexo/dexo/actions/runs/50009730536). These checks do not establish store signing or marketplace installation.

The public [v0.2.30 Chrome, Edge, and Firefox packages](https://github.com/GetDexo/dexo/releases/tag/v0.2.30) matched `EXTENSION_SHA256SUMS` after independent download and passed source-reproducibility store preflight. The exact public packages passed [Chrome/Edge native handoff and selected-link collection](https://github.com/GetDexo/dexo/actions/runs/50004379861), optional Downloads permission checks in [Chrome](https://github.com/GetDexo/dexo/actions/runs/50004395467), [Edge](https://github.com/GetDexo/dexo/actions/runs/50004400701), and [Firefox](https://github.com/GetDexo/dexo/actions/runs/50004385026), plus [Firefox first-run recovery](https://github.com/GetDexo/dexo/actions/runs/50004390316). These checks do not establish store signing or marketplace installation.

The public [v0.2.29 Chrome, Edge, and Firefox packages](https://github.com/GetDexo/dexo/releases/tag/v0.2.29) matched `EXTENSION_SHA256SUMS` after independent download and passed source-reproducibility store preflight. The exact public packages passed [Chrome/Edge native handoff and selected-link collection](https://github.com/GetDexo/dexo/actions/runs/50001162688), optional Downloads permission checks in [Chrome](https://github.com/GetDexo/dexo/actions/runs/50001175765), [Edge](https://github.com/GetDexo/dexo/actions/runs/50001180021), and [Firefox](https://github.com/GetDexo/dexo/actions/runs/50001167023), plus [Firefox first-run recovery](https://github.com/GetDexo/dexo/actions/runs/50001171398). These checks do not establish store signing or marketplace installation. The older runs below remain historical evidence.

The exact public v0.2.27 [Chrome and Edge ZIPs](https://github.com/GetDexo/dexo/actions/runs/49988763214) passed real-browser native-host handoff. [Chrome](https://github.com/GetDexo/dexo/actions/runs/49988775504) and [Edge](https://github.com/GetDexo/dexo/actions/runs/49988780037) optional Downloads permission checks passed with queue confirmation. The v0.2.27 Firefox XPI passed [first-run host setup recovery](https://github.com/GetDexo/dexo/actions/runs/49988771746) and [optional Downloads permission handoff](https://github.com/GetDexo/dexo/actions/runs/49991954216) on Windows. These checks do not establish store signing or marketplace installation.

The [public ZIP collector smoke](https://github.com/GetDexo/dexo/actions/runs/49990436769) also passed for Chrome and Edge. It used the release ZIPs' scripts with a fixture-only host grant added to a disposable unpacked manifest because automated popup opening cannot grant `activeTab`. It checked that the selected link downloaded exact fixture bytes and an unselected link was absent from the queue. The uploaded ZIPs remain unchanged and do not request persistent host access.

The exact public v0.2.26 [Chrome and Edge ZIPs](https://github.com/GetDexo/dexo/actions/runs/49983433769) passed real-browser native-host handoff. [Chrome](https://github.com/GetDexo/dexo/actions/runs/49983446263) and [Edge](https://github.com/GetDexo/dexo/actions/runs/49983450829) optional Downloads permission runs passed with queue confirmation. The v0.2.26 Firefox XPI passed [permission handoff](https://github.com/GetDexo/dexo/actions/runs/49983437926) and [first-run host setup recovery](https://github.com/GetDexo/dexo/actions/runs/49983442060) on Windows. These checks do not establish store signing or marketplace installation.

The exact public v0.2.25 [Chrome and Edge ZIPs](https://github.com/GetDexo/dexo/actions/runs/49979682876) passed real-browser native-host handoff. [Chrome](https://github.com/GetDexo/dexo/actions/runs/49979694668) and [Edge](https://github.com/GetDexo/dexo/actions/runs/49979698061) optional Downloads permission runs passed with queue confirmation. The v0.2.25 Firefox XPI passed [permission handoff](https://github.com/GetDexo/dexo/actions/runs/49979686766) and [first-run host setup recovery](https://github.com/GetDexo/dexo/actions/runs/49979690855) on Windows. These checks do not establish store signing or marketplace installation.

The exact public v0.2.24 [Chrome and Edge ZIPs](https://github.com/GetDexo/dexo/actions/runs/49976123704) passed real-browser native-host handoff. The [Chrome](https://github.com/GetDexo/dexo/actions/runs/49976139231) and [Edge](https://github.com/GetDexo/dexo/actions/runs/49976144255) optional Downloads permission runs accepted the real browser prompts on v0.2.24 and verified that Dexo wrote the local fixture bytes after queue confirmation. The public v0.2.24 Firefox XPI passed [optional permission and native-host handoff](https://github.com/GetDexo/dexo/actions/runs/49976128160) on Windows. These checks use disposable profiles and native hosts; they do not verify store signing, review, or marketplace installation.

The v0.2.24 public Firefox XPI passed a [first-run setup check](https://github.com/GetDexo/dexo/actions/runs/49976132050): with no host registered, the popup showed setup guidance and its add-on ID; after host registration and Retry, it queued and completed a fixture with exact bytes. This tests the upload artifact's onboarding path, not a Mozilla-signed AMO install.

Firefox's manifest declares required `browsingActivity` because a selected
URL is sent to a native app. Firefox 140+ is the supported minimum for its
built-in data disclosure. The separate Downloads permission remains optional.
Review this classification in AMO before publishing if its questionnaire
changes.

## Artwork and screenshots

- `assets/dexo-300.png` is a 300×300 square logo for Edge listing upload. The
  extension archives include 16/32/48/128 PNG icons. Safari's app target has
  a macOS AppIcon asset catalog generated from the same mark.
- `assets/chrome-extension-popup-1280x800.png` and
  `assets/chrome-extension-popup-light-1280x800.png` are real Chrome for Testing
  captures of the current editorial popup in explicit dark and light themes.
  The capture ran after three jobs submitted through the extension completed
  against a local fixture; the popup's recent-job list is below the viewport.
  `assets/chrome-collect-links-1280x800.png` shows real page-link collection
  in Chrome with one link selected before any native handoff.
  `assets/chrome-dexo-queue-1280x800.png` is a real capture of the
  authenticated Dexo queue after three local HTTP fixture jobs completed. The
  queue image is cropped from a full-page screenshot. Neither image contains
  simulated jobs or repainted UI. The localhost URLs and disposable paths are
  test data. Review both images in each publisher dashboard before upload.
- Chrome requires at least one 1280×800 screenshot, up to five. The current Chrome dashboard
  calls its 440×280 promotional tile optional. Edge accepts up to
  six 640×480 or 1280×800 screenshots and may accept a 440×280 tile. Do not
  submit a mockup as a product screenshot.
- `assets/firefox-extension-popup-1280x800.png` is a real Firefox 156.0.1
  WebDriver capture of the temporarily installed popup after the native host
  completed a local fixture job. The localhost URL and job ID are test data.
  Review the image and AMO's current screenshot requirements before upload.
  Mac App Store screenshots still need to be captured from the signed Safari
  app. App Store Connect requires Mac screenshots at supported sizes, such as
  1280×800 or 1440×900.

## First-upload files (v0.2.34)

Upload each **exact** public release asset to its corresponding publisher
account. The two Chromium archives have the same bytes by design, but keep
separate store listings and record their different store-assigned IDs.

| Store | Release asset | SHA-256 |
| --- | --- | --- |
| Chrome | [dexo-chrome.zip](https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-chrome.zip) | `accef20af59fe1b1e0dc9260a94f41a8cf3a4da5d847f71fcc15267875770308` |
| Edge | [dexo-edge.zip](https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-edge.zip) | `accef20af59fe1b1e0dc9260a94f41a8cf3a4da5d847f71fcc15267875770308` |
| Firefox | [dexo-firefox.xpi](https://github.com/GetDexo/dexo/releases/download/v0.2.34/dexo-firefox.xpi) | `24416ab3043dd179249e404b7aa455e94f905c3a0ffdf951efabe858455642d9` |

These are unsigned source packages. Use each store's signed result for public
installation. Verify the download against the release's
[`EXTENSION_SHA256SUMS`](https://github.com/GetDexo/dexo/releases/download/v0.2.34/EXTENSION_SHA256SUMS)
before submission.

## Build artifacts

```sh
python3 -m unittest discover -s scripts -p 'test_package_extensions.py'
python3 scripts/package_extensions.py --version v0.2.34 --output dist/extensions
python3 scripts/validate_store_upload.py --version v0.2.34 --output dist/extensions
```

The build writes deterministic unsigned `dexo-chrome.zip`, `dexo-edge.zip`,
and `dexo-firefox.xpi` archives plus `EXTENSION_SHA256SUMS`. The same Chromium
source is packaged under two names; each store applies its own signing. The script rejects missing or
malformed icon assets and symlinks. Re-run
`python3 scripts/generate_extension_icons.py` only when changing the mark,
then review and commit the resulting assets.

Preflight also rebuilds each archive from the checked-out extension source and
compares its bytes with the proposed upload. This catches a modified ZIP/XPI
even if someone regenerated `EXTENSION_SHA256SUMS` for it. Run preflight from
the same release tag checkout that produced the package; a signed store-delivered
XPI is a different artifact and is not an input to this check.

Run the preflight against the **exact archives to upload** using their release
tag. It checks their manifest versions, permission disclosures, referenced
files, CRCs and SHA-256 file, Chrome/Edge parity, and the committed listing
PNG dimensions and integrity. It runs automatically before the draft release
is created. A passing preflight does not replace the publisher dashboard's
privacy questionnaire, policy review, or human screenshot review.

On a Git tag release, the release workflow packages the same unsigned archives
with `--version "$GITHUB_REF_NAME"` and attaches them to the draft alongside the
portable app archives. This changes only the packaged manifest; the source
manifests remain at their development version. The extension checksum file is
separate from the desktop archive `SHA256SUMS`. The artifacts make manual
store uploads and development testing easier, but are not signed or published
by GitHub. The store publisher must upload and submit each package separately.

The exact public v0.2.19 Firefox XPI passed `web-ext` lint with zero errors and one `KEY_FIREFOX_ANDROID_UNSUPPORTED_BY_MIN_VERSION` warning. Dexo targets desktop Firefox and does not declare `gecko_android`; [Mozilla’s manifest reference](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/manifest.json/browser_specific_settings) says that omitting it leaves the extension available only on desktop Firefox. The linter reported manifest version 3, add-on ID `bridge@getdexo.net`, and version `0.2.19`. Review AMO’s response when submitting the package; do not advertise Android compatibility or raise the desktop minimum solely to silence the warning.

### Reproduce the Chrome/Edge screenshots

On a clean macOS build user with Chrome for Testing, Go, Node 24+, and
ImageMagick installed, run:

```sh
TMPDIR=/private/tmp \
CHROME_FOR_TESTING='/path/to/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing' \
node scripts/chromium_live_smoke.mjs --capture-store-assets
```

To refresh just the popup screenshot with one Chrome for Testing process, use
`--capture-popup-only` instead. The popup capture option was run once on macOS
with `--use-mock-keychain` and completed without an observed keychain prompt;
the full two-process capture has not been rerun since that flag was added.

This launches a disposable Chrome profile with `--use-mock-keychain`, a local
Dexo service, local HTTP
fixture, and native messaging host. It submits three file jobs through the
real popup and verifies their completed state, captures the popup at
1280×800, closes that browser, then opens the real Dexo UI in a second
isolated Chrome process using Dexo's one-time launch code. The script crops
the queue from its full-page screenshot to 1280×800 and validates both PNG
dimensions. It removes temporary profiles and the local service afterward.
The browser may assign new IDs and ephemeral ports on each run, so the image
bytes are not expected to match. The script refuses to run if the clean build
user already has a Dexo native host registration, preventing accidental use
of an existing host. Do not use a personal browser profile for store capture.

## Publisher checklist

### Owner prerequisites for the first submission

1. Choose a monitored publisher and support email. Google requires a verified
   contact email; Mozilla asks for support email and website details. The
   public issue tracker can remain the support website, but a working mailbox
   must be provided in the publisher forms. Do not enter an unverified address
   just because `getdexo.net` is registered.
2. [Register a Chrome Web Store developer account](https://developer.chrome.com/docs/webstore/register)
   with the Google account that should own Dexo. Google charges a one-time
   registration fee and asks the owner to accept its developer agreement.
   The official guide does not specify the amount; the dashboard displays it
   before payment. Set the publisher name, [verify the contact email](https://developer.chrome.com/docs/webstore/set-up-account),
   and [enable two-step verification](https://developer.chrome.com/docs/webstore/using-api).
   Upload the first `dexo-chrome.zip` in the dashboard: Google's API cannot
   create a new item. Complete the listing and privacy forms, then submit it
   for review. Save the assigned extension ID for Dexo native-host setup.
3. [Enroll in the Microsoft Edge program](https://learn.microsoft.com/en-us/microsoft-edge/extensions/publish/create-dev-account)
   at Partner Center. Microsoft documents no registration fee. The Primary
   Owner must use a personal Microsoft account; a GitHub sign-in can create
   one. Choose Individual if publishing personally, or Company only if a
   registered business should be the publisher. The account type cannot be
   changed after enrollment. Accept the agreement and finish verification;
   Company verification can take days or weeks. Once verified, upload
   `dexo-edge.zip`, complete the privacy, listing, and reviewer forms, and
   save the assigned Edge extension ID.
4. [Create or connect a Mozilla Account to AMO](https://extensionworkshop.com/documentation/publish/submitting-an-add-on/),
   set its [AMO display name](https://extensionworkshop.com/documentation/publish/developer-accounts/),
   and submit `dexo-firefox.xpi` for listing and signing. Select Apache-2.0,
   provide the support and privacy details, and include the native-host setup
   steps for reviewers. Preserve the stable `bridge@getdexo.net` add-on ID.
   A GitHub XPI is unsigned and is not a substitute for Mozilla signing.
5. Verify the public support and privacy URLs and review the screenshots,
   listing artwork, permission disclosures, and exact release ZIP/XPI before
   submission. After store publication, install each store package and test
   its native host using the store-assigned Chrome/Edge IDs.
6. For Safari, enroll in the Apple Developer Program and provision both app
   and extension IDs plus the App Group. The app and extension now declare
   sandbox entitlements, and the app uses a user-selected token file to
   connect to an independently installed Dexo service. Build and run this
   signed flow in Safari on supported macOS releases, confirm App Group and
   Downloads-path behavior, capture real screenshots, then archive and submit
   through App Store Connect. The project is still a development scaffold,
   not an App Store release.

No publisher-account session, store API credential, or Apple signing identity
was found in the local build environment on 2026-12-16. This does not prove
whether the owner has accounts elsewhere. No marketplace submission or
publication has been verified. Chrome, Edge, and Firefox publisher dashboards
could not be opened through the connected browser surface during this audit;
their enrollment and verification states remain unconfirmed.

### Updates after the first listings

The initial Chrome and Edge items must be created in their publisher
dashboards. After the stores assign their item IDs, keep those IDs in the
release checklist and register them with `dexo-host-install`; unpacked
development IDs are not a substitute. For later versions, the [Chrome Web
Store API v2](https://developer.chrome.com/docs/webstore/using-api) can upload
an updated ZIP, poll its status, and submit it for review. It requires the
publisher ID, extension ID, and authorized Google credentials. The [Edge
Add-ons update API](https://learn.microsoft.com/en-us/microsoft-edge/extensions/update/api/using-addons-api)
can update an existing published item after the owner enables the Publish API
in Partner Center; its v1.1 flow uses a client ID and API key. Neither API
creates the first store item.

Mozilla's [web-ext signing guide](https://extensionworkshop.com/documentation/develop/getting-started-with-web-ext/)
supports listed first submissions and updates with an AMO API issuer and
secret. Dexo already declares the stable Firefox add-on ID. Before any API
submission, verify the exact release XPI against `EXTENSION_SHA256SUMS`,
extract it into a disposable directory, run `web-ext lint`, and review the
resulting signed XPI and AMO listing. Keep store credentials out of the
repository and release artifacts. After each store publishes an update,
install that store-delivered build in a clean profile and repeat the native
host handoff check.

## Official submission references

- [Chrome publishing](https://developer.chrome.com/docs/webstore/publish),
  [listing assets](https://developer.chrome.com/docs/webstore/cws-dashboard-listing),
  [privacy fields](https://developer.chrome.com/docs/webstore/cws-dashboard-privacy)
- [Microsoft Edge publishing and listing asset sizes](https://learn.microsoft.com/en-us/microsoft-edge/extensions/publish/publish-extension)
- [Mozilla submitting an add-on](https://extensionworkshop.com/documentation/publish/submitting-an-add-on/),
  [add-on policies](https://extensionworkshop.com/documentation/publish/add-on-policies/),
  [Gecko data collection manifest](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/manifest.json/browser_specific_settings)
- [Apple Safari distribution](https://developer.apple.com/documentation/safariservices/distributing-your-safari-web-extension),
  [App Store sandbox requirement](https://developer.apple.com/app-store/review/guidelines/),
  [Mac screenshot sizes](https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications/)
