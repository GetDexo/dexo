//go:build linux || darwin

package torrent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/cenkalti/rain/v2/internal/storage/filestorage"
)

func TestSelectedOpenDoesNotFollowParentOrLeafSymlinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	base, err := filestorage.New(root, 0700)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "target"), []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linkdir")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, _, err := openSelectedFile(base, filepath.Join("linkdir", "target"), 8); err == nil {
		t.Fatal("followed parent symlink")
	}
	if err := os.Symlink(filepath.Join(outside, "target"), filepath.Join(root, "linkfile")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openSelectedFile(base, "linkfile", 8); err == nil {
		t.Fatal("followed leaf symlink")
	}
	data, err := os.ReadFile(filepath.Join(outside, "target"))
	if err != nil || string(data) != "untouched" {
		t.Fatalf("outside file changed: %q, %v", data, err)
	}
}

func TestSelectedOpenCreatesNestedPrivateFile(t *testing.T) {
	root := t.TempDir()
	base, err := filestorage.New(root, 0700)
	if err != nil {
		t.Fatal(err)
	}
	f, exists, err := openSelectedFile(base, filepath.Join("bundle", "middle.bin"), 42)
	if err != nil || exists {
		t.Fatalf("open = %v, exists %v", err, exists)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(root, "bundle", "middle.bin"))
	if err != nil || st.Size() != 42 {
		t.Fatalf("created file: %v, %v", st, err)
	}
	parent, err := os.Stat(filepath.Join(root, "bundle"))
	if err != nil || parent.Mode().Perm()&0077 != 0 {
		t.Fatalf("parent not private: %v, %v", parent, err)
	}
}
