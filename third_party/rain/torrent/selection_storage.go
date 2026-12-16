package torrent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cenkalti/rain/v2/internal/metainfo"
	"github.com/cenkalti/rain/v2/internal/storage"
)

// selectionStorage retains the full file layout for v1 piece hashing while
// keeping unselected file bytes out of the user-visible torrent directory.
// Scratch files are private and persist across a stopped-session restart.
type selectionStorage struct {
	base       storage.Storage
	scratchDir string
	unselected map[string]int
}

func newSelectionStorage(base storage.Storage, files []metainfo.File, selected []bool, scratchDir string) storage.Storage {
	unselected := make(map[string]int)
	for i, file := range files {
		if !selected[i] {
			unselected[file.Path] = i
		}
	}
	return &selectionStorage{base: base, scratchDir: scratchDir, unselected: unselected}
}

func (s *selectionStorage) RootDir() string { return s.base.RootDir() }

func (s *selectionStorage) Open(name string, size int64) (storage.File, bool, error) {
	i, scratch := s.unselected[name]
	if !scratch {
		if err := rejectExistingSymlinks(s.base.RootDir(), name); err != nil {
			return nil, false, err
		}
		return s.base.Open(name, size)
	}
	path := filepath.Join(s.scratchDir, fmt.Sprintf("file-%d", i))
	info, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, false, err
	}
	if err == nil && (!info.Mode().IsRegular() || info.Size() != size) {
		return nil, false, fmt.Errorf("invalid selection scratch file %q", path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, false, err
	}
	if err := f.Truncate(size); err != nil {
		_ = f.Close()
		return nil, false, err
	}
	return f, info != nil, nil
}

// rejectExistingSymlinks prevents selected paths from following preexisting
// links outside the job directory. This check is not atomic with base.Open;
// callers must not expose selection to untrusted local writers yet.
func rejectExistingSymlinks(root, name string) error {
	if filepath.IsAbs(name) || name == "." || name == ".." || filepath.Clean(name) != name || strings.HasPrefix(name, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe selected file path %q", name)
	}
	current := root
	components := append([]string{""}, strings.Split(name, string(os.PathSeparator))...)
	for i, component := range components {
		if component != "" {
			current = filepath.Join(current, component)
		}
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("selected file path crosses symlink %q", current)
		}
		if i < len(components)-1 && !info.IsDir() {
			return fmt.Errorf("selected file parent is not a directory %q", current)
		}
		if i == len(components)-1 && !info.Mode().IsRegular() {
			return fmt.Errorf("selected file is not regular %q", current)
		}
	}
	return nil
}
