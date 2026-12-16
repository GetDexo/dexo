//go:build !linux && !darwin

package torrent

import "github.com/cenkalti/rain/v2/internal/storage"

// The selected job root is an exclusively created private directory. This
// fallback also rejects preexisting links, but does not provide atomic nofollow.
func openSelectedFile(base storage.Storage, name string, size int64) (storage.File, bool, error) {
	if err := rejectExistingSymlinks(base.RootDir(), name); err != nil {
		return nil, false, err
	}
	return base.Open(name, size)
}
