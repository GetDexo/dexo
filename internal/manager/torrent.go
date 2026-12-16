package manager

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
)

// AddTorrent enqueues a magnet link or a local .torrent file. Local metainfo is
// snapshotted so the queued job does not depend on the original file later.
func (m *Manager) AddTorrent(source, dir string, category ...string) (Job, error) {
	return m.addTorrentAt(source, dir, firstCategory(category), nil)
}

func (m *Manager) addTorrentAt(source, dir, category string, notBefore *time.Time) (Job, error) {
	if err := ValidateCategory(category); err != nil {
		return Job{}, err
	}
	if dir == "" {
		return Job{}, errors.New("output directory is required")
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return Job{}, err
	}
	st, err := os.Stat(absolute)
	if err != nil || !st.IsDir() {
		return Job{}, errors.New("output directory does not exist")
	}
	id, err := newJobID()
	if err != nil {
		return Job{}, err
	}
	if torrentadapter.IsMagnet(source) {
		if err := torrentadapter.ValidateMagnet(source); err != nil {
			return Job{}, err
		}
	} else {
		if filepath.Ext(source) != ".torrent" {
			return Job{}, errors.New("source must be a magnet link or local .torrent file")
		}
		f, err := os.Open(source)
		if err != nil {
			return Job{}, err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return Job{}, err
		}
		if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > torrentadapter.MaxTorrentFile {
			return Job{}, fmt.Errorf(".torrent file must be a nonempty regular file of at most %d bytes", torrentadapter.MaxTorrentFile)
		}
		metaDir := filepath.Join(filepath.Dir(m.path), "torrent")
		if err := os.MkdirAll(metaDir, 0700); err != nil {
			return Job{}, err
		}
		dest := torrentadapter.SnapshotPath(filepath.Dir(m.path), id)
		out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return Job{}, err
		}
		_, copyErr := io.Copy(out, f)
		closeErr := out.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(dest)
			if copyErr != nil {
				return Job{}, copyErr
			}
			return Job{}, closeErr
		}
	}
	job, err := m.enqueue(Job{ID: id, Type: "torrent", URL: source, Output: absolute, Category: category, NotBefore: notBefore})
	if err != nil {
		_ = os.Remove(torrentadapter.SnapshotPath(filepath.Dir(m.path), id))
	}
	return job, err
}
