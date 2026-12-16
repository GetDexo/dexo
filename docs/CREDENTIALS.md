# Credential storage design

Dexo supports HTTPS Basic authentication and implicit-TLS FTPS credentials
for queued file jobs through an
interactive terminal prompt. Run `dxo add -type file -o FILE -auth-basic URL`.
The local UI has an equivalent checkbox and username/password fields for an
HTTPS file job. It clears both fields before sending a bounded JSON request to
the authenticated loopback vault endpoint. The endpoint requires the exact
`127.0.0.1:39009` Host and UI Origin plus a loopback peer, and responds only
with an opaque reference. The UI then submits that reference with the job; it
does not place credentials in a URL, job record, or displayed error. If job
validation fails, the service removes a newly captured item only when no job
has claimed it. Closing the UI after capture but before job submission can
leave an unused vault item briefly. The running service expires unclaimed UI
captures after five minutes and retries vault deletion if the vault is
temporarily unavailable. A process crash before expiry can still leave an
unused item; it can be removed through the OS credential manager. Expiry never
deletes a credential reference already committed to a job.
The URL must be HTTPS and must not contain userinfo. The CLI reads the username
and hidden password from the controlling terminal, stores one credential item
in the current user's native vault, and sends only its opaque `dexo-secret:v1:`
reference to the local service. The reference is saved in `jobs.json`; API
responses, `dxo ps`, and `dxo inspect` omit it. Plain HTTP authentication is
rejected because it would send Basic credentials without transport encryption.
For implicit FTPS, use `dxo add -type ftps -o FILE -auth-ftps ftps://host/file`.
For explicit AUTH TLS, use `dxo add -type ftpes -o FILE -auth-ftps ftpes://host/file`.
The same native-vault reference model applies. Dexo verifies control and
data TLS before transfer and never sends credentials over `ftp://`.

The worker resolves the vault item when a job starts or resumes. It attaches
Basic auth only to requests for the original URL's exact HTTPS origin (scheme,
host, and effective port). Cross-origin redirects are followed anonymously;
mirrors always use an anonymous client and separate partial files. If the item
is missing or the vault is locked, the job fails with a generic vault error and
makes no network request. Resume after restoring vault access uses the same
reference. The CLI never accepts a password flag or environment variable.

macOS Keychain, Windows Credential Manager, and Linux Secret Service have
native backends. On Linux, an existing user D-Bus session and unlocked default
collection are required; an unavailable or locked vault fails closed. Existing
anonymous HTTP, FTP, and SFTP paths are unchanged. Signed URL query parameters can still be
visible in job history and should be avoided for secrets. Removing a job does
not delete its vault item, because another job may reuse the reference; users
can remove stale items through their OS credential manager.

## Native backend candidates

| Platform | Native store | Integration path | Failure case |
| --- | --- | --- | --- |
| macOS | [Keychain Services](https://developer.apple.com/documentation/Security/adding-a-password-to-the-keychain) | Direct `SecItemAdd`, `SecItemCopyMatching`, `SecItemUpdate`, and `SecItemDelete` calls through [`purego` v0.9.0](https://github.com/ebitengine/purego), without cgo or subprocesses | Locked or denied keychain item |
| Windows | [Credential Manager](https://learn.microsoft.com/en-us/windows/win32/api/wincred/nf-wincred-credwritew) | Implemented with [`danieljoos/wincred` v1.2.3](https://github.com/danieljoos/wincred), native API calls, no shell; 2,560-byte secret limit | Credential Manager unavailable or access denied |
| Linux | [Secret Service](https://specifications.freedesktop.org/secret-service/latest/description.html) | Direct user-session D-Bus calls through [`godbus/dbus/v5` v5.2.2](https://github.com/godbus/dbus), no shell, prompts, or file fallback | No user session bus, daemon, or unlocked default collection |

[go-keyring/keyring](https://github.com/go-keyring/keyring) claims pure-Go
support for all three stores, but even its first release requires Go 1.26.4;
Dexo targets Go 1.23. [zalando/go-keyring](https://github.com/zalando/go-keyring)
supports older Go versions, but its macOS backend sends secrets to
`/usr/bin/security -i` through a subprocess. Dexo does not use that backend.
An embedded webview or authenticated download engine does not change the vault
requirement.

The macOS adapter passed a live Keychain create/read/update/delete/missing
round trip on macOS arm64 with `CGO_ENABLED=0`. The opt-in test command is
`DEXO_TEST_NATIVE_VAULT=1 go test ./internal/secretref`. The implementation
also cross-builds for macOS amd64; that architecture was not run locally.
The Windows adapter has OS-independent tests for target naming, failure
propagation, and absence of secrets from references. Windows builds compile
with `CGO_ENABLED=0`. CI runs a live Windows Credential Manager round trip
with `DEXO_TEST_NATIVE_VAULT=1 go test ./internal/secretref`; it passed on the
Windows GitHub runner for commit `c73098f`. The Linux adapter passed an opt-in
create/read/replace/delete/missing round trip against GNOME Keyring in a local
Debian container with `dbus-run-session`. CI repeats that test on Ubuntu with
an ephemeral, unlocked Keyring. The Linux code uses the Secret Service
protocol's `plain` session over the current user's Unix-socket D-Bus
connection. It rejects remote bus addresses and does not add a plaintext
storage fallback. It refuses to launch a bus or unlock a collection itself,
and D-Bus operations have a 10-second deadline.

## Current URL guard

HTTP primary URLs and one-shot `dxo get` now reject userinfo and fragments
before enqueue or network use. Mirrors, Metalink URLs, site URLs, proxy URLs,
batch URLs, FTP URLs, and SFTP password URLs already have their own credential
checks. Signed URLs with secrets in query parameters remain visible in job
history; users should avoid submitting them until an explicit secret-handling
path exists.
