package main

import (
	"strings"
	"testing"
)

func TestUILaunchURLCarriesOnlyOneTimeCode(t *testing.T) {
	const code = "one-time-launch-code"
	url := uiLaunchURL(code)
	if !strings.HasSuffix(url, "/ui/#code="+code) || strings.Contains(url, "token=") {
		t.Fatalf("unsafe browser launch URL: %q", url)
	}
}
