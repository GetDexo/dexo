package torrent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cenkalti/rain/v2/internal/metainfo"
	"github.com/cenkalti/rain/v2/internal/storage"
	"github.com/cenkalti/rain/v2/internal/storage/filestorage"
)

// selectionStorage retains the full file layout for v1 piece hashing while
// keeping unselected file bytes out of the user-visible torrent directory.
// Scratch files are private and persist across a stopped-session restart.
type selectionStorage struct {
	base       storage.Storage
	scratch    storage.Storage
	unselected map[string]int
}

func newSelectionStorage(base storage.Storage, files []metainfo.File, selected []bool, scratchDir string) (storage.Storage, error) {
	scratch, err := filestorage.New(scratchDir, 0700)
	if err != nil {
		return nil, err
	}
	unselected := make(map[string]int)
	for i, file := range files {
		if !selected[i] {
			unselected[file.Path] = i
		}
	}
	return &selectionStorage{base: base, scratch: scratch, unselected: unselected}, nil
}

func (s *selectionStorage) RootDir() string { return s.base.RootDir() }

func (s *selectionStorage) Open(name string, size int64) (storage.File, bool, error) {
	i, scratch := s.unselected[name]
	if !scratch {
		return openSelectedFile(s.base, name, size)
	}
	return openSelectedFile(s.scratch, fmt.Sprintf("file-%d", i), size)
}

// rejectExistingSymlinks is the fallback check on platforms without openat.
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
