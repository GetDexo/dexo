# Credential storage design

Dexo does not yet accept saved HTTP, FTP, or FTPS credentials. The existing
anonymous FTP and unauthenticated HTTP paths remain the supported behavior.
`internal/secretref` supplies an opaque, random reference and a fail-closed
vault boundary for future support. `NativeStore()` uses macOS Keychain,
Windows Credential Manager, or Linux Secret Service according to the host OS.
On Linux it requires an existing user D-Bus session and an unlocked default
collection; otherwise operations return `ErrUnavailable`. No job field stores
a credential reference yet, and no user-facing path calls the vault.

The job record must contain only a `dexo-secret:v1:` reference, never a
password, authentication header, cookie, or credential-bearing URL. The vault
item should hold the whole credential, including username when applicable,
under service `net.getdexo.credentials` and the random reference as account.
Only the service worker should resolve it when a job starts. Missing, locked,
or unavailable vaults must pause or fail a job clearly; they must never trigger
an environment variable, command-line, or plaintext file fallback. Deleting a
history record should not delete a vault item still referenced by another job.

Before enabling credentials, the native backend must be tested on all three
platforms, including locked and missing vaults, restart behavior, duplicate
references, deletion, and absence of secrets from `jobs.json`, API responses,
logs, and process arguments. A terminal prompt or protected local UI action
can collect credentials; CLI flags and URLs cannot. The worker must bind HTTP
credentials to the original origin and strip them on redirects to any other
origin. FTP credentials require FTPS with TLS verification; plain FTP should
remain anonymous because it sends credentials without transport protection.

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
