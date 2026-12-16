# FTP and FTPS file downloads

Dexo queues single-connection FTP files with the same list, inspect, pause,
resume, and cancel controls as other jobs. Anonymous plaintext FTP remains
available:

```sh
dxo add -type ftp -o ./archive.zip ftp://example.com/pub/archive.zip
```

For a server that supports **implicit TLS**, use `ftps://`. Its default
control port is 990. Authenticated FTPS prompts in the controlling terminal;
the password is hidden and saved in the current user's native credential
vault. The URL must contain no username or password.

```sh
dxo add -type ftps -o ./archive.zip -auth-ftps ftps://example.com/pub/archive.zip
```

The local UI offers an FTPS file type and the same vault-backed credential
capture. The API accepts `POST /v1/jobs` with
`{"type":"ftps","url":"ftps://example.com/pub/archive.zip","output":"/path/archive.zip","parts":1,"secret_ref":"dexo-secret:v1:..."}`.
The reference is opaque and optional for anonymous FTPS. The API never returns
it. The vault item is resolved only when the job runs or resumes; a missing or
locked vault fails the job before connecting. `ftp://` jobs reject references.
Both schemes reject embedded URL credentials, queries, and fragments.

FTPS verifies the server certificate against system trust roots and its URL
hostname. Dexo completes the control TLS handshake before sending `USER`
or `PASS`, then requires `PBSZ 0` and `PROT P` and a verified TLS handshake
on the passive data connection. It never falls back to cleartext if TLS or
private data negotiation fails. The adapter supports implicit TLS only;
explicit `AUTH TLS` on `ftp://`, client certificates, active mode, and
proxying are not implemented.

The adapter tries EPSV first and falls back to PASV on IPv4. It connects the
data socket to the control peer, ignoring the advertised PASV IP. Binary
downloads publish the destination only after server completion and a matching
`SIZE` when provided.

Pause or shutdown preserves a private partial. `REST` resume requires a
matching `SIZE` and `MDTM` and a matching local partial hash; otherwise it
restarts from zero. An abrupt process exit can also force a restart. FTP and
FTPS do not provide a strong remote content hash; a server replacing a file
while preserving its size and modification time could still yield mixed
bytes. Cancel removes the partial and metadata. Existing destination files
are never replaced.
