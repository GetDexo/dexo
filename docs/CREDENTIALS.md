# Credential storage design

Dexo does not yet accept saved HTTP, FTP, or FTPS credentials. The existing
anonymous FTP and unauthenticated HTTP paths remain the supported behavior.
`internal/secretref` supplies an opaque, random reference and a fail-closed
vault boundary for future support. It does not enable a platform vault by
itself, and no job field stores a credential reference yet.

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
| macOS | [Keychain Services](https://developer.apple.com/documentation/Security/adding-a-password-to-the-keychain) | Security framework via a reviewed Go binding | Locked or denied keychain item |
| Windows | [Credential Manager](https://learn.microsoft.com/en-us/windows/win32/api/wincred/nf-wincred-credwritew) | `CredWriteW`, `CredReadW`, `CredDeleteW` through `x/sys/windows` or reviewed binding | Credential Manager unavailable or access denied |
| Linux | [Secret Service](https://specifications.freedesktop.org/secret-service/latest/description.html) | User session D-Bus through a reviewed Go implementation | No user session bus, daemon, or unlocked collection |

An adapter such as [go-keyring/keyring](https://github.com/go-keyring/keyring)
claims `CGO_ENABLED=0` support for these stores and an unavailable error
without a plaintext fallback. It is a candidate, not a selected dependency;
its backends and transitive licenses need review and live platform tests before
shipping. [zalando/go-keyring](https://github.com/zalando/go-keyring) is another
candidate, but its macOS backend invokes `/usr/bin/security`; its process
argument behavior needs review before use with passwords. An embedded webview
or authenticated download engine does not change the vault requirement.

## Current URL guard

HTTP primary URLs and one-shot `dxo get` now reject userinfo and fragments
before enqueue or network use. Mirrors, Metalink URLs, site URLs, proxy URLs,
batch URLs, FTP URLs, and SFTP password URLs already have their own credential
checks. Signed URLs with secrets in query parameters remain visible in job
history; users should avoid submitting them until an explicit secret-handling
path exists.
