# Metalink v4 downloads

`internal/metalink.Parse(io.Reader)` parses the HTTP(S) subset of [RFC 5854](https://www.rfc-editor.org/rfc/rfc5854.html). It returns files with safe relative names, optional expected size, optional complete-file SHA-256, and HTTP(S) mirrors ordered by RFC priority. FTP and other mirror schemes are ignored; files with no usable HTTP(S) mirror are rejected. The parser does not fetch any URLs.

The parser caps XML input at 4 MiB, nesting at 64 levels, files at 1000, and listed mirrors at 64 per file. It rejects XML directives, duplicate file names and size elements, invalid SHA-256 values, malformed HTTP(S) URLs, traversal paths, absolute paths, and names unsafe on common desktop filesystems. It accepts relative subdirectories such as `releases/app.bin`, as RFC 5854 permits.

## Queue a manifest

Use `dxo add -type metalink -dir ./downloads -parts 4 https://example.com/release.meta4`, or select **Metalink** in `dxo ui`. The destination directory must exist. Dexo fetches and snapshots the manifest when you add the job. One persistent job may contain multiple files; CLI and UI pause, resume, cancel, and inspect it through the same queue. The job record retains mirror URLs, expected sizes, and SHA-256 hashes across service restarts.

The transfer engine tries HTTP(S) mirrors in priority order. A failed mirror is followed by the next. It checks any declared size and complete-file SHA-256 **before publishing**. Each file must declare at least one of those checks. A size-only manifest checks length but cannot detect a same-length content change. Dexo does not combine ranges from different mirrors. Output names stay within the selected directory, existing path components cannot be symlinks, and existing files are not overwritten.

Piece hashes, signatures, FTP mirrors, local `.meta4` files, and `metaurl` torrent sources are not yet supported.
