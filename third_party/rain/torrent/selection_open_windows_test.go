package torrent

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cenkalti/rain/v2/internal/storage/filestorage"
)

func selectedWindowsBase(t *testing.T, root string) *filestorage.FileStorage {
	t.Helper()
	base, err := filestorage.New(root, 0700)
	if err != nil {
		t.Fatal(err)
	}
	return base
}

func TestSelectedOpenWindowsCreatesAndReopensNestedFile(t *testing.T) {
	root := t.TempDir()
	base := selectedWindowsBase(t, root)
	name := filepath.Join("bundle", "middle.bin")
	f, exists, err := openSelectedFile(base, name, 42)
	if err != nil || exists {
		t.Fatalf("first open: exists=%v err=%v", exists, err)
	}
	if _, err := f.WriteAt([]byte("wanted"), 0); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	f, exists, err = openSelectedFile(base, name, 42)
	if err != nil || !exists {
		t.Fatalf("reopen: exists=%v err=%v", exists, err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, name))
	if err != nil || len(got) != 42 || string(got[:6]) != "wanted" {
		t.Fatalf("file content: %q, %v", got, err)
	}
}

func TestSelectedOpenWindowsRejectsJunctionsAndOutsideWrites(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "sentinel.bin"), []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "junction")
	if output, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
		t.Fatalf("create junction: %v: %s", err, output)
	}
	base := selectedWindowsBase(t, root)
	if _, _, err := openSelectedFile(base, filepath.Join("junction", "sentinel.bin"), 100); err == nil {
		t.Fatal("followed parent junction")
	}
	if _, _, err := openSelectedFile(selectedWindowsBase(t, link), "sentinel.bin", 100); err == nil {
		t.Fatal("followed root junction")
	}
	// The selected storage root itself is a real directory, but an ancestor
	// component of its absolute path resolves through a junction.
	if err := os.Mkdir(filepath.Join(outside, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openSelectedFile(selectedWindowsBase(t, filepath.Join(link, "child")), "new.bin", 100); err == nil {
		t.Fatal("followed intermediate ancestor junction")
	}
	if _, err := os.Stat(filepath.Join(outside, "child", "new.bin")); !os.IsNotExist(err) {
		t.Fatalf("wrote through intermediate ancestor junction: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(outside, "sentinel.bin"))
	if err != nil || string(got) != "unchanged" {
		t.Fatalf("outside file changed: %q, %v", got, err)
	}
}

func TestSelectedOpenWindowsRejectsLeafLinksAndBadNames(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	base := selectedWindowsBase(t, root)
	for _, name := range []string{"", "..", `..\escape`, `C:\escape`, `bundle/escape`, `bundle:stream`} {
		if _, _, err := openSelectedFile(base, name, 1); err == nil {
			t.Errorf("accepted unsafe name %q", name)
		}
	}
	target := filepath.Join(outside, "sentinel.bin")
	if err := os.WriteFile(target, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.bin")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("file symlink privilege unavailable: %v", err)
	}
	if _, _, err := openSelectedFile(base, "link.bin", 100); err == nil {
		t.Fatal("followed leaf symlink")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "unchanged" {
		t.Fatalf("outside file changed: %q, %v", got, err)
	}
}
