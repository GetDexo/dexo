# Batch URL input

`internal/batch.Parse` accepts a UTF-8 text stream containing one HTTP or HTTPS URL per line. Blank lines and lines whose first nonspace character is `#` are ignored. A UTF-8 byte order mark is accepted at the start of the file. URLs retain their input order, including duplicates; `#` inside a URL remains part of that URL.

The parser trims surrounding whitespace, rejects whitespace within a URL and embedded URL credentials, and returns a line-numbered error for a bad URL or a line that exceeds its limit. Input is bounded by default to 1,000 URLs, 1 MiB total, and 4,096 bytes per line. Callers can set limits explicitly. An invalid batch returns no partial URL list.

The package is a parser, not a queue command yet. A future `dxo batch FILE` integration should parse the entire file before creating jobs, then enqueue URLs in order using the same validation and destination rules as `dxo add`. The integration should detect output path collisions before submission and report each queued job ID. It should not silently deduplicate entries or extract browser credentials.
