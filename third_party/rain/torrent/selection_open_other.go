//go:build !linux && !darwin && !windows

package torrent

import (
	"fmt"
	"github.com/cenkalti/rain/v2/internal/storage"
	"os"
)

// The selected job root is an exclusively created private directory. This
// fallback also rejects preexisting links, but does not provide atomic nofollow.
func openSelectedFile(base storage.Storage, name string, size int64) (storage.File, bool, error) {
	if err := rejectExistingSymlinks(base.RootDir(), name); err != nil {
		return nil, false, err
	}
	return base.Open(name, size)
}

func validateSelectionScratchDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("scratch path is not a private real directory")
	}
	return nil
}
