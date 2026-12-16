# Metalink v4 parser

`internal/metalink.Parse(io.Reader)` parses the HTTP(S) subset of [RFC 5854](https://www.rfc-editor.org/rfc/rfc5854.html). It returns files with safe relative names, optional expected size, optional complete-file SHA-256, and HTTP(S) mirrors ordered by RFC priority. FTP and other mirror schemes are ignored; files with no usable HTTP(S) mirror are rejected. The parser does not fetch any URLs.

The parser caps XML input at 4 MiB, nesting at 64 levels, files at 1000, and listed mirrors at 64 per file. It rejects XML directives, duplicate file names and size elements, invalid SHA-256 values, malformed HTTP(S) URLs, traversal paths, absolute paths, and names unsafe on common desktop filesystems. It accepts relative subdirectories such as `releases/app.bin`, as RFC 5854 permits.

## Integration plan

Add a `dxo add-metalink PATH` command that calls `metalink.Parse` on a local `.meta4` file. For each parsed file, create one queue job with its mirror list, expected size, and SHA-256. Place the output under a user-selected destination root. Before writing, ensure the joined path stays inside that root and that existing path components do not redirect through symlinks. Use the existing no-overwrite publication behavior.

The transfer engine should try mirrors in priority order and verify the entire output against the declared size and SHA-256 **before publishing**. A mirror that fails either check must be discarded. Do not combine byte ranges from different mirrors until the engine verifies they represent the same bytes; a shared filename is not proof. Retain the hash and size in the durable job record so restart and UI inspection preserve the same checks. Without a declared SHA-256, indicate that content integrity is unverified.

The current package is a parser only. It does not yet add Metalink jobs to the CLI, service, or UI, and it does not process piece hashes, signatures, or `metaurl` torrent sources. This keeps unsupported metadata from silently weakening verification.
