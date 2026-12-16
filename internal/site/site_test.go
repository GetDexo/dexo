package site

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestArgs(t *testing.T) {
	dir := t.TempDir()
	got, err := (Config{URL: "https://example.com/watch?v=1", Dir: dir}).Args()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--paths", dir, "--print", "after_move:filepath", "--no-playlist", "--", "https://example.com/watch?v=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q; want %q", got, want)
	}
}

func TestRejectsInvalidInput(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []Config{
		{URL: "file:///etc/passwd", Dir: dir},
		{URL: "https://example.com", Dir: filepath.Join(dir, "missing")},
	} {
		if _, err := c.Args(); err == nil {
			t.Fatalf("expected error for %+v", c)
		}
	}
}
