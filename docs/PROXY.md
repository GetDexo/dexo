# Per-job HTTP proxies

File and Metalink jobs can use an unauthenticated HTTP or HTTPS proxy. Submit `proxy_url` with `POST /v1/jobs`, for example:

```json
{"type":"file","url":"https://example.com/archive.zip","output":"/path/to/archive.zip","parts":4,"proxy_url":"http://proxy.example:8080"}
```

For a Metalink job, use `type: "metalink"` and an output `dir`. Dexo uses the same proxy for the initial manifest fetch and every mirror request. Redirects, range requests, and retries stay on that job's proxy. HTTPS downloads use an HTTP `CONNECT` tunnel when the proxy is HTTP. HTTPS proxy URLs establish TLS to the proxy itself.

The proxy URL must be an absolute `http://` or `https://` URL with a host and optional port. Paths, queries, fragments, usernames, and passwords are rejected. Proxy authentication is unsupported because job records are stored and displayed by the CLI and UI. A proxy value is saved with the job so a resumed transfer uses the same route. FTP, SFTP, and site-media jobs do not accept `proxy_url`.

When `proxy_url` is empty, Dexo keeps its existing HTTP behavior, including the Go HTTP transport's `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` environment settings. An explicit per-job proxy takes precedence over those environment settings for that job.
