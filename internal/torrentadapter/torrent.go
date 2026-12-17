// Package torrentadapter runs BitTorrent jobs using Rain with a separate resume
// database per Dexo job. The manager owns queue and cancellation semantics.
package torrentadapter

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/torrentselect"
	"github.com/cenkalti/rain/v2/torrent"
)

const MaxTorrentFile = 10 << 20

type Config struct {
	ID, Source, Dir, StateDir string
	OnProgress                func(done, total int64)
	// DisableDHT confines deterministic local tests to explicitly supplied peers.
	DisableDHT bool
	// DownloadKBps is a per-session download cap. Zero uses Rain's default.
	DownloadKBps int64
	// SelectedFiles selects exact paths from the job's saved metainfo snapshot.
	// nil keeps the full-torrent behavior.
	SelectedFiles []string
}

func ValidateMagnet(source string) error {
	_, err := MagnetInfoHash(source)
	return err
}

// MagnetInfoHash returns the canonical v1 hash used to bind preview metadata.
func MagnetInfoHash(source string) (string, error) {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "magnet" {
		return "", errors.New("expected a magnet link")
	}
	for _, xt := range u.Query()["xt"] {
		if !strings.HasPrefix(strings.ToLower(xt), "urn:btih:") {
			continue
		}
		hash := xt[len("urn:btih:"):]
		if len(hash) == 40 {
			if value, err := hex.DecodeString(hash); err == nil {
				return hex.EncodeToString(value), nil
			}
		}
		if len(hash) == 32 {
			if value, err := base32.StdEncoding.DecodeString(strings.ToUpper(hash)); err == nil {
				return hex.EncodeToString(value), nil
			}
		}
	}
	return "", errors.New("magnet link requires a valid v1 btih info hash")
}

func IsMagnet(source string) bool { return strings.HasPrefix(strings.ToLower(source), "magnet:") }

func SnapshotPath(stateDir, id string) string {
	return filepath.Join(stateDir, "torrent", id+".torrent")
}
func databasePath(stateDir, id string) string { return filepath.Join(stateDir, "torrent", id+".db") }
func scratchPath(stateDir, id string) string {
	return filepath.Join(stateDir, "torrent", id+".scratch")
}
func selectionPath(stateDir, id string) string {
	return filepath.Join(stateDir, "torrent", id+".selection.json")
}
func recoveryPath(stateDir, id string) string {
	return filepath.Join(stateDir, "torrent", id+".verify")
}

func Cleanup(stateDir, id, dir string) {
	// A database only proves Rain started; the output path can have been
	// replaced during a pause or after a process restart. Legacy jobs without
	// markers keep their output rather than risk removing unrelated files.
	root := filepath.Join(dir, id)
	owned, _, _ := ownership(stateDir, root, id)
	_ = os.Remove(SnapshotPath(stateDir, id))
	_ = os.Remove(databasePath(stateDir, id))
	_ = os.Remove(selectionPath(stateDir, id))
	_ = os.Remove(recoveryPath(stateDir, id))
	_ = os.RemoveAll(scratchPath(stateDir, id))
	if owned {
		_ = os.RemoveAll(root)
	}
	_ = os.Remove(ownerStatePath(stateDir, id))
}

func inspectSelectionSnapshot(path string) (torrent.InspectedMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return torrent.InspectedMeta{}, fmt.Errorf("open torrent selection snapshot: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return torrent.InspectedMeta{}, err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > MaxTorrentFile {
		return torrent.InspectedMeta{}, errors.New("torrent selection snapshot must be a nonempty regular file within the metadata size limit")
	}
	return torrent.InspectMetaInfo(f)
}

func Run(ctx context.Context, cfg Config) (_ []string, runErr error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.ID == "" || cfg.Dir == "" || cfg.StateDir == "" {
		return nil, errors.New("torrent job ID, output directory and state directory are required")
	}
	if cfg.ID == "." || cfg.ID == ".." || filepath.Base(cfg.ID) != cfg.ID {
		return nil, errors.New("invalid torrent job ID")
	}
	if cfg.SelectedFiles != nil && len(cfg.SelectedFiles) == 0 {
		return nil, errors.New("file selection requires a nonempty list")
	}
	if err := os.MkdirAll(filepath.Join(cfg.StateDir, "torrent"), 0700); err != nil {
		return nil, err
	}
	dbInfo, dbErr := os.Lstat(databasePath(cfg.StateDir, cfg.ID))
	if dbErr != nil && !os.IsNotExist(dbErr) {
		return nil, dbErr
	}
	if dbErr == nil && !dbInfo.Mode().IsRegular() {
		return nil, errors.New("torrent resume database must be a regular file")
	}
	_, selectionErr := os.Stat(selectionPath(cfg.StateDir, cfg.ID))
	if selectionErr != nil && !os.IsNotExist(selectionErr) {
		return nil, selectionErr
	}
	if cfg.SelectedFiles == nil && selectionErr == nil {
		return nil, errors.New("torrent resume requires its original file selection")
	}
	// Canonicalize the parent for both selected and full torrents. A changed
	// symlink must not redirect a resumed job to an unrelated output tree.
	absolute, err := filepath.Abs(cfg.Dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absolute, 0700); err != nil {
		return nil, err
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, err
	}
	cfg.Dir = canonical
	jobRoot := filepath.Join(canonical, cfg.ID)
	if st, err := os.Lstat(jobRoot); err == nil {
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || (cfg.SelectedFiles != nil && runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0) {
			return nil, errors.New("torrent resume requires its private real output directory")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	} else if dbErr == nil {
		return nil, errors.New("torrent resume output directory is missing")
	}
	owned, marked, err := ownership(cfg.StateDir, jobRoot, cfg.ID)
	if err != nil {
		return nil, err
	}
	if dbErr == nil && !owned {
		// Older sessions did not persist an output ownership marker. Their
		// original directory cannot be distinguished from a same-named
		// replacement, so resuming into it could overwrite unrelated files.
		return nil, errors.New("torrent resume output ownership cannot be verified; preserve the existing files and start a new job")
	}
	if dbErr != nil && !owned {
		if marked {
			return nil, errors.New("torrent output ownership is incomplete")
		}
		// Claim the job root atomically before Rain can write into it. A
		// preexisting directory may be user data, even with this job ID.
		if err := os.Mkdir(jobRoot, 0700); err != nil {
			return nil, fmt.Errorf("create private torrent output: %w", err)
		}
		if err := createOwnership(cfg.StateDir, jobRoot, cfg.ID); err != nil {
			_ = os.Remove(jobRoot)
			return nil, fmt.Errorf("mark private torrent output: %w", err)
		}
		owned = true
	}
	c := torrent.DefaultConfig
	c.Database = databasePath(cfg.StateDir, cfg.ID)
	c.DataDir = cfg.Dir
	c.DataDirIncludesTorrentID = true
	c.ResumeOnStartup = false
	c.RPCEnabled = false
	// Each job owns a separate Rain session. Rain's default per-session port
	// range does not coordinate with other sessions, so simultaneous jobs can
	// select the same peer port. Port zero lets the OS allocate a free one.
	c.PortBegin, c.PortEnd = 0, 1
	c.DHTPort = 0 // A separate Rain session per job must not contend for the default port.
	if cfg.DisableDHT {
		c.DHTEnabled = false
		c.Host = "127.0.0.1"
	}
	c.MaxOpenFiles = 0
	c.SpeedLimitDownload = cfg.DownloadKBps
	if cfg.SelectedFiles != nil {
		c.FilePermissions = 0700
	}
	s, err := torrent.NewSession(c)
	if err != nil {
		return nil, fmt.Errorf("start torrent session: %w", err)
	}
	defer func() {
		if err := s.Close(); runErr == nil && err != nil {
			runErr = err
		}
		if runErr == nil && owned {
			// Only a fully closed successful session may clear the markers.
			// A failed or paused job still needs them to resume or cancel.
			if err := clearOwnership(cfg.StateDir, jobRoot, cfg.ID); err != nil {
				runErr = fmt.Errorf("clear torrent output ownership: %w", err)
			}
		}
		if cfg.SelectedFiles != nil && runErr == nil {
			_ = os.RemoveAll(scratchPath(cfg.StateDir, cfg.ID))
		}
	}()
	t := s.GetTorrent(cfg.ID)
	if t == nil {
		opt := &torrent.AddTorrentOptions{ID: cfg.ID, Stopped: true, StopAfterDownload: true}
		if IsMagnet(cfg.Source) && cfg.SelectedFiles == nil {
			if err := ValidateMagnet(cfg.Source); err != nil {
				return nil, err
			}
			t, err = s.AddURI(cfg.Source, opt)
		} else {
			f, openErr := os.Open(SnapshotPath(cfg.StateDir, cfg.ID))
			if openErr != nil {
				return nil, fmt.Errorf("open torrent snapshot: %w", openErr)
			}
			t, err = s.AddTorrent(f, opt)
			_ = f.Close()
		}
		if err != nil {
			return nil, fmt.Errorf("add torrent: %w", err)
		}
	}
	// A resumed session may already contain a torrent for this job ID. Bind it
	// to the source magnet just as we bind a fresh metadata snapshot, rather
	// than silently continuing another swarm when the stored URL changed.
	if IsMagnet(cfg.Source) {
		hash, err := MagnetInfoHash(cfg.Source)
		if err != nil || t.InfoHash().String() != hash {
			return nil, errors.New("torrent metadata does not match magnet info hash")
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var selection *torrentselect.Plan
	var selectedFilePaths map[string]bool
	if cfg.SelectedFiles != nil {
		meta, err := inspectSelectionSnapshot(SnapshotPath(cfg.StateDir, cfg.ID))
		if err != nil {
			return nil, err
		}
		if meta.InfoHash.String() != t.InfoHash().String() {
			return nil, errors.New("torrent selection snapshot does not match resume info hash")
		}
		fs, err := t.Files()
		if err != nil {
			return nil, err
		}
		if len(meta.Files) != t.Stats().FileCount {
			return nil, errors.New("torrent selection snapshot has a different file layout")
		}
		files := make([]torrentselect.File, len(meta.Files))
		padding := make([]bool, len(meta.Files))
		var realIndex int
		for i, file := range meta.Files {
			files[i] = torrentselect.File{Path: filepath.ToSlash(file.Path), Length: file.Length}
			padding[i] = file.Padding
			if file.Padding {
				continue
			}
			if realIndex >= len(fs) || filepath.ToSlash(fs[realIndex].Path()) != files[i].Path || fs[realIndex].Length() != file.Length {
				return nil, errors.New("torrent selection snapshot has a different file layout")
			}
			realIndex++
		}
		if realIndex != len(fs) {
			return nil, errors.New("torrent selection snapshot has a different file layout")
		}
		plan, err := torrentselect.BuildWithPadding(files, padding, int64(meta.PieceLength), cfg.SelectedFiles)
		if err != nil {
			return nil, err
		}
		selectedFilePaths = make(map[string]bool, len(cfg.SelectedFiles))
		for i, selected := range plan.Selected {
			if selected {
				selectedFilePaths[files[i].Path] = true
			}
		}
		manifest, err := json.Marshal(struct {
			InfoHash string   `json:"info_hash"`
			Files    []string `json:"files"`
		}{t.InfoHash().String(), cfg.SelectedFiles})
		if err != nil {
			return nil, err
		}
		manifestFile := selectionPath(cfg.StateDir, cfg.ID)
		if selectionErr == nil {
			previous, err := os.ReadFile(manifestFile)
			if err != nil {
				return nil, err
			}
			if string(previous) != string(manifest) {
				return nil, errors.New("torrent file selection differs from resume state")
			}
		} else {
			if dbErr == nil {
				return nil, errors.New("torrent resume database lacks file selection state")
			}
			if err := os.WriteFile(manifestFile, manifest, 0600); err != nil {
				return nil, err
			}
		}
		if err := t.ConfigureSelection(plan.Selected, plan.Wanted, scratchPath(cfg.StateDir, cfg.ID)); err != nil {
			return nil, err
		}
		selection = &plan
	}
	// A copied legacy output is untrusted until Rain has hashed every piece.
	// Verify operates only on the fresh, marked destination and persists a new
	// bitfield, replacing claims from the old resume database.
	if _, err := os.Stat(recoveryPath(cfg.StateDir, cfg.ID)); err == nil {
		if err := validateRecoveredTree(jobRoot); err != nil {
			return nil, err
		}
		if err := t.Verify(); err != nil {
			return nil, fmt.Errorf("verify recovered torrent: %w", err)
		}
		stopped := t.NotifyStop()
		select {
		case err := <-stopped:
			if err != nil {
				return nil, fmt.Errorf("verify recovered torrent: %w", err)
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if err := os.Remove(recoveryPath(cfg.StateDir, cfg.ID)); err != nil {
			return nil, fmt.Errorf("finish recovered torrent verification: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := t.Start(); err != nil {
		return nil, fmt.Errorf("start torrent: %w", err)
	}
	complete := t.NotifyComplete()
	stopped := t.NotifyStop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	progress := func() {
		if cfg.OnProgress != nil {
			if selection != nil {
				completed, total := t.SelectionProgress()
				cfg.OnProgress(completed, total)
				return
			}
			st := t.Stats()
			cfg.OnProgress(st.Bytes.Completed, st.Bytes.Total)
		}
	}
	completedFiles := func() ([]string, error) {
		fs, err := t.Files()
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(fs))
		var total int64
		for _, f := range fs {
			if selection != nil && !selectedFilePaths[filepath.ToSlash(f.Path())] {
				continue
			}
			total += f.Length()
			path := filepath.Join(t.Dir(), f.Path())
			if rel, err := filepath.Rel(t.Dir(), path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				return nil, errors.New("torrent contains an unsafe file path")
			}
			out = append(out, path)
		}
		// Rain clears its live completed-byte counter after StopAfterDownload.
		// A closed completion channel means every piece was hash verified.
		if cfg.OnProgress != nil {
			cfg.OnProgress(total, total)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return out, nil
	}
	progress()
	for {
		select {
		case <-ctx.Done():
			_ = t.Stop()
			return nil, ctx.Err()
		case <-complete:
			return completedFiles()
		case err := <-stopped:
			select {
			case <-complete:
				return completedFiles()
			default:
			}
			st := t.Stats()
			if err == nil && st.Bytes.Total > 0 && st.Bytes.Completed == st.Bytes.Total {
				return completedFiles()
			}
			if err == nil {
				err = errors.New("torrent stopped before completion")
			}
			return nil, err
		case <-ticker.C:
			progress()
		}
	}
}
