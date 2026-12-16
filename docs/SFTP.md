# SFTP downloads

Dexo can queue a single SFTP file with `sftp://user@host/absolute/path/to/file`. The service API accepts `POST /v1/jobs` with `{"type":"sftp","url":"sftp://user@host/path/to/file","output":"/path/to/local/file","parts":1}`. The job uses the same list, inspect, pause, resume, and cancel controls as other queued downloads.

The machine must have an SSH agent available through `SSH_AUTH_SOCK` (or the default OpenSSH agent pipe on Windows), with a key already loaded for the remote account. Dexo asks that agent to sign SSH authentication challenges. It does not read or store private keys or passwords. Passwords in SFTP URLs are rejected before a job is saved.

Dexo verifies the remote host against `~/.ssh/known_hosts` using the OpenSSH file format. An absent, untrusted, changed, or revoked host key stops the transfer. Verify a server's fingerprint through a trusted channel before adding it to `known_hosts`; a key collected from the same unverified connection does not establish trust.

Paused transfers keep a private partial file. Dexo resumes only when the remote size and modification time still match and the local partial hash verifies; otherwise it starts over. SFTP server timestamps are not a cryptographic version identifier. A server that replaces a file with the same size and timestamp could still yield mixed bytes. Completed files are published without overwriting an existing destination. Cancel removes the partial and its metadata.

On macOS and Linux, the agent connection uses the Unix-domain socket named by `SSH_AUTH_SOCK`. On Windows, it uses the local named pipe in `SSH_AUTH_SOCK`, or the default OpenSSH agent pipe `\\.\pipe\openssh-ssh-agent` when the variable is unset. Windows pipe support cross-builds, but it has not yet been exercised on a Windows host.

## Dependencies and notices

This adapter uses [Go's SSH packages](https://pkg.go.dev/golang.org/x/crypto/ssh) from `golang.org/x/crypto` v0.41.0 ([BSD-3-Clause license](https://github.com/golang/crypto/blob/v0.41.0/LICENSE)) and `github.com/pkg/sftp` v1.13.10 ([BSD-2-Clause license](https://github.com/pkg/sftp/blob/v1.13.10/LICENSE)). Their transitive modules are `golang.org/x/sys` v0.35.0 ([BSD-3-Clause license](https://github.com/golang/sys/blob/v0.35.0/LICENSE)) and `github.com/kr/fs` v0.1.0 ([BSD-3-Clause license](https://github.com/kr/fs/blob/v0.1.0/LICENSE)). Exact upstream license texts are included in `third_party/` in source and release archives. These versions support Go 1.23.
