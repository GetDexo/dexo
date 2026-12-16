package main

import (
	"strings"
	"testing"
)

func TestManifestRestrictions(t *testing.T) {
	id := strings.Repeat("a", 32)
	chrome, err := newManifest("/tmp/dexo-native-host", "chrome", id)
	if err != nil || len(chrome.AllowedOrigins) != 1 || chrome.AllowedOrigins[0] != "chrome-extension://"+id+"/" {
		t.Fatalf("Chrome manifest: %+v, %v", chrome, err)
	}
	if len(chrome.AllowedExtensions) != 0 {
		t.Fatal("Chrome manifest allowed Firefox extensions")
	}
	firefox, err := newManifest("/tmp/dexo-native-host", "firefox", "bridge@getdexo.net")
	if err != nil || len(firefox.AllowedExtensions) != 1 || len(firefox.AllowedOrigins) != 0 {
		t.Fatalf("Firefox manifest: %+v, %v", firefox, err)
	}
	if _, err := newManifest("/tmp/dexo-native-host", "chrome", "invalid"); err == nil {
		t.Fatal("invalid extension ID accepted")
	}
}
