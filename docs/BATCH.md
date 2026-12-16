# Batch URL input

`internal/batch.Parse` accepts a UTF-8 text stream containing one HTTP or HTTPS URL per line. Blank lines and lines whose first nonspace character is `#` are ignored. A UTF-8 byte order mark is accepted at the start of the file. URLs retain their input order, including duplicates; `#` inside a URL remains part of that URL.

The parser trims surrounding whitespace, rejects whitespace within a URL and embedded URL credentials, and returns a line-numbered error for a bad URL or a line that exceeds its limit. Input is bounded by default to 1,000 URLs, 1 MiB total, and 4,096 bytes per line. Callers can set limits explicitly. An invalid batch returns no partial URL list.

Use `dxo batch -dir ./downloads URLs.txt` or pipe input to `dxo batch -dir ./downloads -`. The directory must already exist. `-parts N` sets the HTTP connection limit per job, and `-json` emits one JSON job record per line. Each destination gets a numbered filename derived from the URL path, such as `0001-archive.zip`; query strings are excluded. Duplicate URLs remain separate jobs.

The CLI parses the entire list and checks destination collisions before submitting any job. It then enqueues URLs in order through the same service as `dxo add`, printing each job ID. If service submission fails partway through, earlier queued jobs remain and the error reports how many were accepted. The command does not extract browser credentials.
