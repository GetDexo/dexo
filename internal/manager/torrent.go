package manager

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/GetDexo/dexo/internal/torrentselect"
)

const magnetPreviewTTL = 30 * time.Minute

func (m *Manager) magnetPreviewPath(id string) string {
	return filepath.Join(filepath.Dir(m.path), "torrent", "previews", id+".torrent")
}

// PreviewTorrent fetches magnet metadata only and stores the exact validated
// metainfo privately. The returned ID binds a later selected job to these bytes.
func (m *Manager) PreviewTorrent(ctx context.Context, source string) (torrentadapter.Preview, error) {
	if !torrentadapter.IsMagnet(source) {
		return torrentadapter.PreviewLocal(source)
	}
	preview, data, err := torrentadapter.PreviewMagnet(ctx, source)
	if err != nil {
		return torrentadapter.Preview{}, err
	}
	if err := ctx.Err(); err != nil {
		return torrentadapter.Preview{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	dir := filepath.Join(filepath.Dir(m.path), "torrent", "previews")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return torrentadapter.Preview{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return torrentadapter.Preview{}, err
	}
	active := 0
	for _, entry := range entries {
		st, err := entry.Info()
		if err != nil {
			continue
		}
		if time.Since(st.ModTime()) > magnetPreviewTTL {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
			continue
		}
		active++
	}
	if active >= 100 {
		return torrentadapter.Preview{}, errors.New("too many pending magnet previews; retry later")
	}
	id, err := newJobID()
	if err != nil {
		return torrentadapter.Preview{}, err
	}
	f, err := os.OpenFile(m.magnetPreviewPath(id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return torrentadapter.Preview{}, err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(m.magnetPreviewPath(id))
		if writeErr != nil {
			return torrentadapter.Preview{}, writeErr
		}
		return torrentadapter.Preview{}, closeErr
	}
	preview.MetadataID = id
	return preview, nil
}

// AddTorrent enqueues a magnet link or a local .torrent file. Local metainfo is
// snapshotted so the queued job does not depend on the original file later.
func (m *Manager) AddTorrent(source, dir string, category ...string) (Job, error) {
	return m.addTorrentAt(source, dir, firstCategory(category), nil, nil, "", "")
}

// RecoverLegacyTorrent requires the caller to name the exact legacy root.
// It copies files to a fresh destination and changes only this job's output
// parent. The queued run verifies every piece before any network transfer.
func (m *Manager) RecoverLegacyTorrent(ctx context.Context, id, confirmedRoot, destinationParent string) (Job, error) {
	m.mu.Lock()
	j := m.jobs[id]
	if j == nil {
		m.mu.Unlock()
		return Job{}, os.ErrNotExist
	}
	if j.Type != "torrent" || (j.State != Paused && j.State != Failed) || m.recovering[id] {
		m.mu.Unlock()
		return Job{}, errors.New("only paused or failed legacy torrent jobs can be recovered")
	}
	expected, err := filepath.Abs(filepath.Join(j.Output, id))
	if err != nil {
		m.mu.Unlock()
		return Job{}, err
	}
	confirmed, err := filepath.Abs(confirmedRoot)
	if err != nil || filepath.Clean(confirmed) != filepath.Clean(expected) {
		m.mu.Unlock()
		return Job{}, fmt.Errorf("confirm the exact legacy output path: %s", expected)
	}
	m.recovering[id] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.recovering, id)
		m.mu.Unlock()
	}()
	stateDir := filepath.Dir(m.path)
	parent, rollback, err := torrentadapter.RecoverLegacyCopy(ctx, stateDir, id, expected, destinationParent)
	if err != nil {
		return Job{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := *j
	j.Output = parent
	j.State = Paused
	j.Error = ""
	j.UpdatedAt = time.Now().UTC()
	if err := m.saveLocked(); err != nil {
		*j = old
		rollback()
		return Job{}, err
	}
	return cloneJob(*j), nil
}

// AddTorrentSelected queues exact local .torrent paths from a previous preview.
// The preview's info hash must match the metainfo snapshot stored for this job.
func (m *Manager) AddTorrentSelected(source, dir string, selected []string, infoHash string, category ...string) (Job, error) {
	return m.addTorrentAt(source, dir, firstCategory(category), nil, selected, infoHash, "")
}

func (m *Manager) addTorrentAt(source, dir, category string, notBefore *time.Time, selected []string, expectedHash, metadataID string) (Job, error) {
	if err := ValidateCategory(category); err != nil {
		return Job{}, err
	}
	if selected != nil && (len(selected) == 0 || len(selected) > 4096 || expectedHash == "") {
		return Job{}, errors.New("selected torrent files require 1–4096 paths and a preview info_hash")
	}
	if selected == nil && expectedHash != "" {
		return Job{}, errors.New("info_hash requires selected_files")
	}
	if metadataID != "" && (selected == nil || !torrentadapter.IsMagnet(source)) {
		return Job{}, errors.New("metadata_id requires selected magnet files")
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
	isMagnet := torrentadapter.IsMagnet(source)
	if isMagnet {
		if selected != nil {
			if len(metadataID) != 12 {
				return Job{}, errors.New("selected magnet files require a preview metadata_id")
			}
			if _, err := hex.DecodeString(metadataID); err != nil {
				return Job{}, errors.New("invalid metadata_id")
			}
		}
		if err := torrentadapter.ValidateMagnet(source); err != nil {
			return Job{}, err
		}
	} else if filepath.Ext(source) != ".torrent" {
		return Job{}, errors.New("source must be a magnet link or local .torrent file")
	}
	if !isMagnet || selected != nil {
		copySource := source
		if metadataID != "" {
			copySource = m.magnetPreviewPath(metadataID)
		}
		f, err := os.Open(copySource)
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
		if metadataID != "" && time.Since(st.ModTime()) > magnetPreviewTTL {
			return Job{}, errors.New("magnet preview expired; inspect files again")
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
		inputCloseErr := f.Close()
		closeErr := out.Close()
		if copied > torrentadapter.MaxTorrentFile {
			_ = os.Remove(dest)
			return Job{}, fmt.Errorf(".torrent file exceeds %d bytes while snapshotting", torrentadapter.MaxTorrentFile)
		}
		if copyErr != nil || inputCloseErr != nil || closeErr != nil {
			_ = os.Remove(dest)
			if copyErr != nil {
				return Job{}, copyErr
			}
			if inputCloseErr != nil {
				return Job{}, inputCloseErr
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
		if metadataID != "" {
			magnetHash, err := torrentadapter.MagnetInfoHash(source)
			if err != nil || preview.InfoHash != magnetHash {
				_ = os.Remove(snapshot)
				return Job{}, errors.New("magnet source does not match preview metadata")
			}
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
	} else if metadataID != "" {
		_ = os.Remove(m.magnetPreviewPath(metadataID))
	}
	return job, err
}
