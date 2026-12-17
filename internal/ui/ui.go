// Package ui serves Dexo's local browser-based control panel. The page
// exchanges a one-time launch code for the local API token and retains it in
// browser session storage for reloads.
package ui

import (
	"embed"
	"net/http"
)

//go:embed index.html app.js batch.js queue.js drop.js mirrors.js auth.js torrent.js bootstrap.js theme.js style.css logo.png logo-dark.png fonts/*
var assets embed.FS

// Handler serves only the UI shell and static assets. Mount it at /ui/ beside
// manager.Handler, which serves the authenticated /v1/jobs endpoints.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var name, contentType string
		switch r.URL.Path {
		case "/ui", "/ui/":
			name, contentType = "index.html", "text/html; charset=utf-8"
		case "/ui/app.js":
			name, contentType = "app.js", "text/javascript; charset=utf-8"
		case "/ui/batch.js":
			name, contentType = "batch.js", "text/javascript; charset=utf-8"
		case "/ui/queue.js":
			name, contentType = "queue.js", "text/javascript; charset=utf-8"
		case "/ui/drop.js":
			name, contentType = "drop.js", "text/javascript; charset=utf-8"
		case "/ui/mirrors.js":
			name, contentType = "mirrors.js", "text/javascript; charset=utf-8"
		case "/ui/auth.js":
			name, contentType = "auth.js", "text/javascript; charset=utf-8"
		case "/ui/torrent.js":
			name, contentType = "torrent.js", "text/javascript; charset=utf-8"
		case "/ui/bootstrap.js":
			name, contentType = "bootstrap.js", "text/javascript; charset=utf-8"
		case "/ui/theme.js":
			name, contentType = "theme.js", "text/javascript; charset=utf-8"
		case "/ui/style.css":
			name, contentType = "style.css", "text/css; charset=utf-8"
		case "/ui/logo.png":
			name, contentType = "logo.png", "image/png"
		case "/ui/logo-dark.png":
			name, contentType = "logo-dark.png", "image/png"
		case "/ui/fonts/manrope-latin.woff2":
			name, contentType = "fonts/manrope-latin.woff2", "font/woff2"
		case "/ui/fonts/newsreader-latin.woff2":
			name, contentType = "fonts/newsreader-latin.woff2", "font/woff2"
		case "/ui/fonts/jetbrains-mono-latin.woff2":
			name, contentType = "fonts/jetbrains-mono-latin.woff2", "font/woff2"
		default:
			http.NotFound(w, r)
			return
		}
		data, err := assets.ReadFile(name)
		if err != nil {
			http.Error(w, "UI unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; connect-src 'self'; img-src 'self' data:; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
	})
}
