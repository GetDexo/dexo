# Local UI integration

Mount `ui.Handler()` at `/ui` and `/ui/` on the same loopback `http.ServeMux` as the authenticated `/v1/jobs` API. For example:

```go
mux := http.NewServeMux()
mux.Handle("/ui", ui.Handler())
mux.Handle("/ui/", ui.Handler())
mux.Handle("/v1/", manager.Handler(m, token))
```

The CLI should open `http://127.0.0.1:39009/ui/#token=TOKEN`, where `TOKEN` is the private service token. URL fragments are not sent to the HTTP server. The page moves the token to browser session storage and clears the fragment from history, then includes it as a bearer token in same-origin API calls. The static HTML, CSS, and JS contain no token or job data.

The UI supports adding direct HTTP(S) files and yt-dlp site jobs, showing active and finished jobs, inspecting details, and pausing, resuming, or canceling jobs. HTTP jobs show received bytes and a progress bar when the server provides a total size. An optional expected SHA-256 digest verifies a complete HTTP file before it is published. A full file destination path or an existing site output folder is currently required by the API.
