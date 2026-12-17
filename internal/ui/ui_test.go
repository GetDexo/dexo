package ui

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestHandlerServesAssetsWithSecurityHeaders(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/ui/", "/ui/app.js", "/ui/batch.js", "/ui/queue.js", "/ui/drop.js", "/ui/mirrors.js", "/ui/auth.js", "/ui/torrent.js", "/ui/bootstrap.js", "/ui/theme.js", "/ui/style.css", "/ui/logo.png", "/ui/logo-dark.png", "/ui/fonts/manrope-latin.woff2", "/ui/fonts/newsreader-latin.woff2", "/ui/fonts/jetbrains-mono-latin.woff2"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusOK || r.Body.Len() == 0 {
			t.Fatalf("%s: status %d, body %d", path, r.Code, r.Body.Len())
		}
		if !strings.Contains(r.Header().Get("Content-Security-Policy"), "connect-src 'self'") {
			t.Fatalf("%s: missing CSP", path)
		}
		if !strings.Contains(r.Header().Get("Content-Security-Policy"), "font-src 'self'") {
			t.Fatalf("%s: missing local font CSP", path)
		}
		if r.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: missing no-store", path)
		}
	}
	for _, path := range []string{"/ui/nope", "/v1/jobs"} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, r.Code)
		}
	}
}

func TestFormControlsHaveLabelsAndDescribedByTargets(t *testing.T) {
	page, err := assets.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(page)
	ids := make(map[string]bool)
	for _, match := range regexp.MustCompile(`\bid="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		if ids[match[1]] {
			t.Errorf("duplicate id %q", match[1])
		}
		ids[match[1]] = true
	}
	labels := make(map[string]bool)
	for _, match := range regexp.MustCompile(`<label\b[^>]*\bfor="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		labels[match[1]] = true
	}
	for _, match := range regexp.MustCompile(`<(?:input|textarea|select)\b[^>]*>`).FindAllString(html, -1) {
		id := regexp.MustCompile(`\bid="([^"]+)"`).FindStringSubmatch(match)
		if id == nil {
			// A checkbox can be labeled by its enclosing label.
			if !strings.Contains(match, `type="checkbox"`) {
				t.Errorf("control has no id: %s", match)
			}
			continue
		}
		if !labels[id[1]] && !strings.Contains(match, `type="checkbox"`) {
			t.Errorf("control %q has no matching label", id[1])
		}
		if described := regexp.MustCompile(`\baria-describedby="([^"]+)"`).FindStringSubmatch(match); described != nil {
			for _, target := range strings.Fields(described[1]) {
				if !ids[target] {
					t.Errorf("control %q references missing description %q", id[1], target)
				}
			}
		}
	}
}

func TestHandlerRejectsWrites(t *testing.T) {
	r := httptest.NewRecorder()
	Handler().ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/ui/", nil))
	if r.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d", r.Code)
	}
}

func TestBrowserLaunchExchangesOneTimeCodeAndRetainsReloadSession(t *testing.T) {
	script, err := assets.ReadFile("bootstrap.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(script)
	for _, required := range []string{`get("code")`, `history.replaceState`, `fetch("/v1/ui/exchange"`, `sessionStorage.setItem("dexoToken", result.token)`} {
		if !strings.Contains(js, required) {
			t.Fatalf("UI bootstrap missing %q", required)
		}
	}
	if strings.Contains(js, `get("token")`) || strings.Contains(js, `#token=`) {
		t.Fatal("UI still accepts a persistent token from the launch URL")
	}
	app, err := assets.ReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(app), `sessionStorage.getItem("dexoToken")`) || !strings.Contains(string(app), `DexoBootstrap.exchangeLaunchCode(launchCode)`) {
		t.Fatal("UI does not retain exchanged token across reload")
	}
}
