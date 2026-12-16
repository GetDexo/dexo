package updatecheck

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func testClient(status int, body string) *http.Client {
	return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != latestAPI || r.URL.Scheme != "https" || r.URL.User != nil || r.Header.Get("Authorization") != "" || r.Header.Get("Accept") != "application/vnd.github+json" {
			return nil, errors.New("unsafe release request")
		}
		return response(status, body), nil
	})}
}

func TestSemverComparison(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"v1.2.3", "v1.2.3+build.2", 0},
		{"1.2.3-alpha.2", "v1.2.3-alpha.10", -1},
		{"v1.2.3-rc.1", "v1.2.3", -1},
		{"v1.10.0", "v1.9.99", 1},
		{"v1.2.3-alpha", "v1.2.3-1", 1},
		{"v1.2.3-1", "v1.2.3-1.1", -1},
	} {
		a, err := parseVersion(tc.a)
		if err != nil {
			t.Fatal(err)
		}
		b, err := parseVersion(tc.b)
		if err != nil {
			t.Fatal(err)
		}
		got := compare(a, b)
		if got != tc.want {
			t.Fatalf("%s vs %s: got %d want %d", tc.a, tc.b, got, tc.want)
		}
	}
	for _, bad := range []string{"", "dev", "1.2", "1.2.3.4", "v01.2.3", "1.02.3", "1.2.3-01", "1.2.3+bad!", "1.2.3\n", "1.2.3-", "18446744073709551616.0.0"} {
		if _, err := parseVersion(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestCheckVersionStatuses(t *testing.T) {
	client := testClient(200, `{"tag_name":"v1.2.3","draft":false,"prerelease":false,"html_url":"http://evil.example/secret"}`)
	for _, tc := range []struct {
		current, status string
		available       *bool
	}{
		{"v1.2.2", "update_available", boolPtr(true)},
		{"v1.2.3", "up_to_date", boolPtr(false)},
		{"v1.3.0", "ahead", boolPtr(false)},
		{"dev", "unknown", nil},
	} {
		result, err := check(context.Background(), tc.current, client)
		if err != nil {
			t.Fatal(err)
		}
		if result.Status != tc.status || (result.UpdateAvailable == nil) != (tc.available == nil) || (result.UpdateAvailable != nil && *result.UpdateAvailable != *tc.available) {
			t.Fatalf("%s: %+v", tc.current, result)
		}
		if result.ReleaseURL != "https://github.com/GetDexo/dexo/releases/tag/v1.2.3" {
			t.Fatalf("unsafe release URL: %s", result.ReleaseURL)
		}
	}
}
func boolPtr(value bool) *bool { return &value }

func TestCheckRejectsInvalidReleaseResponses(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{404, `{}`},
		{302, `{}`},
		{500, `{"error":"secret"}`},
		{200, `{"tag_name":"v1.2.3","draft":true}`},
		{200, `{"tag_name":"v1.2.3","prerelease":true}`},
		{200, `{"tag_name":"v1.2.3\nsecret"}`},
		{200, `{"tag_name":"v01.2.3"}`},
		{200, `{"tag_name":"v1.2.3"`},
		{200, strings.Repeat("x", maxResponseBytes+1)},
	} {
		if _, err := check(context.Background(), "v1.0.0", testClient(tc.status, tc.body)); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("status %d accepted or leaked body: %v", tc.status, err)
		}
	}
}

func TestCheckHonorsCancellation(t *testing.T) {
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := check(ctx, "v1.0.0", client); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestCheckDoesNotFollowRedirect(t *testing.T) {
	calls := 0
	client := releaseClient(roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		res := response(http.StatusFound, "")
		res.Header.Set("Location", "http://example.invalid/release")
		return res, nil
	}))
	if _, err := check(context.Background(), "v1.0.0", client); err == nil || calls != 1 {
		t.Fatalf("redirect accepted or followed: calls=%d err=%v", calls, err)
	}
}

func TestCheckOptionalTokenUsesOnlyFixedEndpoint(t *testing.T) {
	const token = "private-ci-token"
	calls := 0
	client := releaseClient(roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != latestAPI || r.Header.Get("Authorization") != "Bearer "+token {
			return nil, errors.New("unexpected authenticated request")
		}
		res := response(http.StatusFound, "")
		res.Header.Set("Location", "https://example.invalid/steal")
		return res, nil
	}))
	if _, err := checkWithToken(context.Background(), "v1.0.0", client, token); err == nil || strings.Contains(err.Error(), token) || calls != 1 {
		t.Fatalf("unsafe token handling: calls=%d err=%v", calls, err)
	}
}
