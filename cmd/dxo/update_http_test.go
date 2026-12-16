package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/GetDexo/dexo/internal/updatecheck"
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
