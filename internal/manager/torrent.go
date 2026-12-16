package manager

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/GetDexo/dexo/internal/torrentselect"
)

// AddTorrent enqueues a magnet link or a local .torrent file. Local metainfo is
// snapshotted so the queued job does not depend on the original file later.
func (m *Manager) AddTorrent(source, dir string, category ...string) (Job, error) {
	return m.addTorrentAt(source, dir, firstCategory(category), nil, nil, "")
}

// AddTorrentSelected queues exact local .torrent paths from a previous preview.
// The preview's info hash must match the metainfo snapshot stored for this job.
func (m *Manager) AddTorrentSelected(source, dir string, selected []string, infoHash string, category ...string) (Job, error) {
	return m.addTorrentAt(source, dir, firstCategory(category), nil, selected, infoHash)
}

func (m *Manager) addTorrentAt(source, dir, category string, notBefore *time.Time, selected []string, expectedHash string) (Job, error) {
	if err := ValidateCategory(category); err != nil {
		return Job{}, err
	}
	if selected != nil && (len(selected) == 0 || len(selected) > 4096 || expectedHash == "") {
		return Job{}, errors.New("selected torrent files require 1–4096 paths and a preview info_hash")
	}
	if selected == nil && expectedHash != "" {
		return Job{}, errors.New("info_hash requires selected_files")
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
		if selected != nil {
			return Job{}, errors.New("file selection requires a local .torrent file; magnets download all files")
		}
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
		copied, copyErr := io.Copy(out, io.LimitReader(f, torrentadapter.MaxTorrentFile+1))
		closeErr := out.Close()
		if copied > torrentadapter.MaxTorrentFile {
			_ = os.Remove(dest)
			return Job{}, fmt.Errorf(".torrent file exceeds %d bytes while snapshotting", torrentadapter.MaxTorrentFile)
		}
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(dest)
			if copyErr != nil {
				return Job{}, copyErr
			}
			return Job{}, closeErr
		}
	}
	var selectedBytes int64
	if selected != nil {
		snapshot := torrentadapter.SnapshotPath(filepath.Dir(m.path), id)
		preview, err := torrentadapter.PreviewLocal(snapshot)
		if err != nil {
			_ = os.Remove(snapshot)
			return Job{}, err
		}
		if preview.InfoHash != expectedHash {
			_ = os.Remove(snapshot)
			return Job{}, errors.New("torrent metadata changed since preview; inspect files again")
		}
		plan, err := torrentselect.Build(preview.Files, int64(preview.PieceLength), selected)
		if err != nil {
			_ = os.Remove(snapshot)
			return Job{}, err
		}
		if plan.SelectedBytes == 0 {
			_ = os.Remove(snapshot)
			return Job{}, errors.New("selected torrent files contain no bytes")
		}
		selectedBytes = plan.SelectedBytes
	}
	job, err := m.enqueue(Job{ID: id, Type: "torrent", URL: source, Output: absolute, Category: category, NotBefore: notBefore, SelectedFiles: append([]string(nil), selected...), TotalBytes: selectedBytes})
	if err != nil {
		_ = os.Remove(torrentadapter.SnapshotPath(filepath.Dir(m.path), id))
	}
	return job, err
}
