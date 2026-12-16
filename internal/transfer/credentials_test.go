package transfer

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
)

func TestDownloadRejectsURLCredentialsBeforeNetwork(t *testing.T) {
	called := false
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return nil, nil
	})}
	for _, raw := range []string{"https://alice:private-password@example.com/file", "https://alice@example.com/file", "https://example.com/file#private-password"} {
		if err := Download(context.Background(), Config{URL: raw, Output: filepath.Join(t.TempDir(), "out"), Parts: 1, Client: client}); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if called {
		t.Fatal("sent a request before validating the URL")
	}
}
