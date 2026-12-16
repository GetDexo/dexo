package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/GetDexo/dexo/internal/updatecheck"
)

func TestUpdateCheckOutputAndArguments(t *testing.T) {
	old := version
	version = "v1.0.0"
	defer func() { version = old }()
	available := true
	check := func(_ context.Context, current string) (updatecheck.Result, error) {
		if current != "v1.0.0" {
			t.Fatalf("current version %q", current)
		}
		return updatecheck.Result{CurrentVersion: current, LatestVersion: "v1.1.0", Status: "update_available", UpdateAvailable: &available, ReleaseURL: "https://github.com/GetDexo/dexo/releases/tag/v1.1.0"}, nil
	}
	var out bytes.Buffer
	if err := runUpdate(context.Background(), []string{"check"}, &out, check); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "v1.1.0") || !strings.Contains(out.String(), "https://github.com/") {
		t.Fatalf("text output: %s", out.String())
	}
	out.Reset()
	if err := runUpdate(context.Background(), []string{"check", "-json"}, &out, check); err != nil {
		t.Fatal(err)
	}
	var result updatecheck.Result
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Status != "update_available" || result.UpdateAvailable == nil || !*result.UpdateAvailable {
		t.Fatalf("JSON output: %s, %v", out.String(), err)
	}
	for _, args := range [][]string{{}, {"install", "-unknown"}, {"prepare", "-to", "x"}, {"check", "extra"}, {"check", "-unknown"}} {
		if err := runUpdate(context.Background(), args, &out, check); err == nil {
			t.Fatalf("accepted args %q", args)
		}
	}
	if err := runUpdate(context.Background(), []string{"check"}, &out, func(context.Context, string) (updatecheck.Result, error) {
		return updatecheck.Result{}, errors.New("offline")
	}); err == nil {
		t.Fatal("network failure hidden")
	}
}

func TestUpdateCommandQuoting(t *testing.T) {
	if got := shellQuote("/tmp/a'b $x"); got != `'/tmp/a'"'"'b $x'` {
		t.Fatalf("POSIX quote = %q", got)
	}
	if got := powershellQuote(`C:\Dexo's app`); got != `'C:\Dexo''s app'` {
		t.Fatalf("PowerShell quote = %q", got)
	}
}
