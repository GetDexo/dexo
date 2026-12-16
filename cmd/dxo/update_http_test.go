package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GetDexo/dexo/internal/updatecheck"
	"github.com/GetDexo/dexo/internal/updateprepare"
)

func TestUpdateCheckHandlerRequiresTokenAndChecksOnRequest(t *testing.T) {
	calls := 0
	check := func(_ context.Context, current string) (updatecheck.Result, error) {
		calls++
		if current != "v0.2.13" {
			t.Fatalf("checked version %q", current)
		}
		available := true
		return updatecheck.Result{CurrentVersion: current, LatestVersion: "v0.2.14", Status: "update_available", UpdateAvailable: &available, ReleaseURL: "https://github.com/GetDexo/dexo/releases/tag/v0.2.14"}, nil
	}
	handler := updateCheckHandler("secret", "v0.2.13", check)
	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/v1/update/check", nil))
	if unauthorized.Code != http.StatusUnauthorized || calls != 0 {
		t.Fatalf("unauthorized check: status %d, calls %d", unauthorized.Code, calls)
	}
	request := httptest.NewRequest(http.MethodGet, "/v1/update/check", nil)
	request.Header.Set("Authorization", "Bearer secret")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || calls != 1 || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authenticated check: status %d, calls %d, cache %q", response.Code, calls, response.Header().Get("Cache-Control"))
	}
	var result updatecheck.Result
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Status != "update_available" || result.LatestVersion != "v0.2.14" {
		t.Fatalf("unexpected result: %+v, %v", result, err)
	}
}

func TestUpdateInstallRequiresAuthAndExactLatestVersionBeforeHandoff(t *testing.T) {
	checks, prepares, launches := 0, 0, 0
	stopped := make(chan struct{}, 1)
	available := true
	status := "update_available"
	latestVersion := "v0.2.14"
	var managedErr error
	handler := updateInstallHandler("secret", "v0.2.13",
		func(_ context.Context, current string) (updatecheck.Result, error) {
			checks++
			if current != "v0.2.13" {
				t.Fatalf("current version %q", current)
			}
			return updatecheck.Result{CurrentVersion: current, LatestVersion: latestVersion, Status: status, UpdateAvailable: &available}, nil
		},
		func() error { return managedErr },
		func(_ context.Context, version, parent string, client *http.Client) (updateprepare.Prepared, error) {
			prepares++
			if version != "v0.2.14" || parent != "" || client != nil {
				t.Fatalf("unsafe prepare arguments: %q, %q, %v", version, parent, client)
			}
			return updateprepare.Prepared{Version: version, Directory: "/tmp/verified/dexo-v0.2.14", Installer: "/tmp/verified/dexo-v0.2.14/dexo-install"}, nil
		},
		func(prepared updateprepare.Prepared, target string) (string, error) {
			launches++
			if prepared.Version != "v0.2.14" || target != "" {
				t.Fatalf("unsafe launch arguments: %+v, %q", prepared, target)
			}
			return "/tmp/verified/update-result.txt", nil
		},
		func() { stopped <- struct{}{} },
	)
	request := func(auth, origin, version string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/v1/update/install", strings.NewReader(`{"version":"`+version+`"}`))
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		return r
	}
	for _, tc := range []struct {
		auth, origin, version string
		status                int
	}{
		{"", "http://" + address, "v0.2.14", http.StatusUnauthorized},
		{"Bearer secret", "https://example.com", "v0.2.14", http.StatusForbidden},
		{"Bearer secret", "http://" + address, "dev", http.StatusBadRequest},
		{"Bearer secret", "http://" + address, "v0.2.12", http.StatusConflict},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request(tc.auth, tc.origin, tc.version))
		if response.Code != tc.status {
			t.Fatalf("status for %q: got %d, want %d", tc.version, response.Code, tc.status)
		}
	}
	if prepares != 0 || launches != 0 {
		t.Fatalf("unsafe handoff before confirmation: prepares %d, launches %d", prepares, launches)
	}
	status = "unknown"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request("Bearer secret", "http://"+address, "v0.2.14"))
	if response.Code != http.StatusConflict || prepares != 0 {
		t.Fatalf("unknown build accepted: %d, prepares %d", response.Code, prepares)
	}
	status = "update_available"
	latestVersion = "v0.2.15"
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request("Bearer secret", "http://"+address, "v0.2.14"))
	if response.Code != http.StatusConflict || prepares != 0 {
		t.Fatalf("stale version accepted: %d, prepares %d", response.Code, prepares)
	}
	latestVersion = "v0.2.14"
	managedErr = errors.New("not helper-managed")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request("Bearer secret", "http://"+address, "v0.2.14"))
	if response.Code != http.StatusConflict || prepares != 0 {
		t.Fatalf("foreign installation accepted: %d, prepares %d", response.Code, prepares)
	}
	managedErr = nil
	ctx, cancel := context.WithCancel(context.Background())
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request("Bearer secret", "http://"+address, "v0.2.14").WithContext(ctx))
	if response.Code != http.StatusOK || prepares != 1 || launches != 1 {
		t.Fatalf("handoff: status %d, prepares %d, launches %d", response.Code, prepares, launches)
	}
	select {
	case <-stopped:
		t.Fatal("service stopped before response completed")
	default:
	}
	var result updateInstallResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.ResultPath != "/tmp/verified/update-result.txt" {
		t.Fatalf("response: %+v, %v", result, err)
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("service did not stop after response")
	}
}
