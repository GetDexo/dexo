package manager

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/GetDexo/dexo/internal/torrentadapter"
)

var (
	ErrJobNotFound    = errors.New("job not found")
	ErrJobNotFinished = errors.New("job is not finished")
)

// Delete removes a finished job record. Downloaded output is never removed.
// A canceled job with a worker still shutting down is not safe to delete yet.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil {
		return fmt.Errorf("%w: %w", ErrJobNotFound, os.ErrNotExist)
	}
	if m.recovering[id] {
		return fmt.Errorf("%w: torrent recovery is in progress", ErrJobNotFinished)
	}
	if j.State != Completed && j.State != Failed && j.State != Canceled {
		return fmt.Errorf("%w: cannot delete %s job", ErrJobNotFinished, j.State)
	}
	if m.cancel[id] != nil {
		return fmt.Errorf("%w: worker is still stopping", ErrJobNotFinished)
	}
	delete(m.jobs, id)
	if err := m.saveLocked(); err != nil {
		m.jobs[id] = j
		return err
	}
	// Cleanup is deliberately best effort. The durable history deletion has
	// already succeeded; uncertain or modified files are left in place.
	m.cleanupHistoryMetadata(*j)
	return nil
}

func validHistoryID(id string) bool {
	if len(id) != 12 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func (m *Manager) cleanupHistoryMetadata(j Job) {
	if !validHistoryID(j.ID) {
		return
	}
	switch j.Type {
	case "file":
		removeOwnedResume(partialPath(j), []string{j.URL})
		for i, mirror := range j.Mirrors {
			removeOwnedResume(fileMirrorPartialPath(j, i+1), []string{mirror})
		}
	case "ftp", "ftps", "ftpes", "sftp":
		removeOwnedResume(partialPath(j), []string{j.URL})
	case "metalink":
		for i, file := range j.Metalink {
			urls := make([]string, 0, len(file.Mirrors))
			for _, mirror := range file.Mirrors {
				urls = append(urls, mirror.URL)
			}
			removeOwnedResume(metalinkPartialPath(j, i), urls)
			for mirrorIndex := 1; mirrorIndex < len(file.Mirrors); mirrorIndex++ {
				removeOwnedResume(metalinkMirrorPartialPath(j, i, mirrorIndex), []string{file.Mirrors[mirrorIndex].URL})
			}
		}
	case "torrent":
		state := filepath.Join(filepath.Dir(m.path), "torrent")
		stateInfo, err := os.Lstat(state)
		if err != nil || !stateInfo.IsDir() {
			return
		}
		torrentadapter.ReleaseHistoryOwnership(filepath.Dir(m.path), j.ID, j.Output)
		removeOwnedTorrentSelection(j, state)
		removeRegular(filepath.Join(state, j.ID+".torrent"))
		removeRegular(filepath.Join(state, j.ID+".db"))
	}
}

// A selected job may leave pieces for unselected files in its private scratch
// directory. Only remove them when the saved selection and metainfo still
// identify this job. Never touch the downloaded output under j.Output.
func removeOwnedTorrentSelection(j Job, state string) {
	if len(j.SelectedFiles) == 0 {
		return
	}
	stateInfo, err := os.Lstat(state)
	if err != nil || !stateInfo.IsDir() {
		return
	}
	manifestPath := filepath.Join(state, j.ID+".selection.json")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil || !manifestInfo.Mode().IsRegular() || manifestInfo.Size() > 64<<10 {
		return
	}
	snapshot := filepath.Join(state, j.ID+".torrent")
	snapshotInfo, err := os.Lstat(snapshot)
	if err != nil || !snapshotInfo.Mode().IsRegular() {
		return
	}
	preview, err := torrentadapter.PreviewLocal(snapshot)
	if err != nil {
		return
	}
	if torrentadapter.IsMagnet(j.URL) {
		hash, err := torrentadapter.MagnetInfoHash(j.URL)
		if err != nil || hash != preview.InfoHash {
			return
		}
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil || len(data) > 64<<10 {
		return
	}
	var record struct {
		InfoHash string   `json:"info_hash"`
		Files    []string `json:"files"`
	}
	if json.Unmarshal(data, &record) != nil || record.InfoHash != preview.InfoHash || len(record.Files) != len(j.SelectedFiles) {
		return
	}
	for i, file := range j.SelectedFiles {
		if record.Files[i] != file {
			return
		}
	}
	scratch := filepath.Join(state, j.ID+".scratch")
	if info, err := os.Lstat(scratch); err == nil && info.IsDir() {
		_ = os.RemoveAll(scratch)
	}
	removeRegular(manifestPath)
}

func removeOwnedResume(partial string, urls []string) {
	meta := partial + ".json"
	info, err := os.Lstat(meta)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64<<10 {
		return
	}
	f, err := os.Open(meta)
	if err != nil {
		return
	}
	data, readErr := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	closeErr := f.Close()
	if readErr != nil || closeErr != nil || len(data) > 64<<10 {
		return
	}
	var record struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(data, &record) != nil || record.URL == "" {
		return
	}
	owned := false
	for _, url := range urls {
		if record.URL == url {
			owned = true
			break
		}
	}
	if !owned {
		return
	}
	removeRegular(partial)
	removeRegular(meta)
}

func removeRegular(path string) {
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() {
		_ = os.Remove(path)
	}
}
