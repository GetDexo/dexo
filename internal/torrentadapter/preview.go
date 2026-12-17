package torrentadapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/GetDexo/dexo/internal/torrentselect"
	"github.com/cenkalti/rain/v2/torrent"
)

// Preview describes metainfo without downloading payload files.
type Preview struct {
	InfoHash    string               `json:"info_hash"`
	PieceLength uint32               `json:"piece_length"`
	Files       []torrentselect.File `json:"files"`
	MetadataID  string               `json:"metadata_id,omitempty"`
}

func PreviewLocal(source string) (Preview, error) {
	if filepath.Ext(source) != ".torrent" {
		return Preview{}, errors.New("source must be a local .torrent file")
	}
	f, err := os.Open(source)
	if err != nil {
		return Preview{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Preview{}, err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > MaxTorrentFile {
		return Preview{}, fmt.Errorf(".torrent file must be a nonempty regular file of at most %d bytes", MaxTorrentFile)
	}
	return previewFromReader(f)
}

func PreviewBytes(data []byte) (Preview, error) {
	if len(data) == 0 || len(data) > MaxTorrentFile {
		return Preview{}, fmt.Errorf(".torrent metadata must be 1–%d bytes", MaxTorrentFile)
	}
	return previewFromReader(bytes.NewReader(data))
}

func previewFromReader(r io.Reader) (Preview, error) {
	meta, err := torrent.InspectMetaInfo(r)
	if err != nil {
		return Preview{}, err
	}
	layout := make([]torrentselect.File, len(meta.Files))
	padding := make([]bool, len(meta.Files))
	files := make([]torrentselect.File, 0, len(meta.Files))
	for i, file := range meta.Files {
		entry := torrentselect.File{Path: filepath.ToSlash(file.Path), Length: file.Length}
		layout[i], padding[i] = entry, file.Padding
		if !file.Padding {
			files = append(files, entry)
		}
	}
	if _, err := torrentselect.BuildWithPadding(layout, padding, int64(meta.PieceLength), nil); err != nil {
		return Preview{}, err
	}
	return Preview{InfoHash: meta.InfoHash.String(), PieceLength: meta.PieceLength, Files: files}, nil
}

// PreviewMagnet discovers metadata only; the caller owns and snapshots the returned bytes.
// Context cancellation closes the isolated session and no payload files are allocated.
func PreviewMagnet(ctx context.Context, source string) (Preview, []byte, error) {
	if len(source) > 4096 {
		return Preview{}, nil, errors.New("magnet link exceeds 4096 bytes")
	}
	if err := ValidateMagnet(source); err != nil {
		return Preview{}, nil, err
	}
	root, err := os.MkdirTemp("", "dexo-magnet-preview-")
	if err != nil {
		return Preview{}, nil, err
	}
	defer os.RemoveAll(root)
	cfg := torrent.DefaultConfig
	cfg.Database = filepath.Join(root, "preview.db")
	cfg.DataDir = filepath.Join(root, "data")
	cfg.RPCEnabled = false
	cfg.ResumeOnStartup = false
	cfg.DHTPort = 0
	cfg.MaxMetadataSize = MaxTorrentFile
	cfg.MaxTorrentSize = MaxTorrentFile
	cfg.MaxOpenFiles = 0
	cfg.TrackerHTTPTimeout = 5 * time.Second
	cfg.DNSResolveTimeout = 3 * time.Second
	session, err := torrent.NewSession(cfg)
	if err != nil {
		return Preview{}, nil, err
	}
	defer session.Close()
	t, err := session.AddURI(source, &torrent.AddTorrentOptions{ID: "preview", Stopped: true, StopAfterMetadata: true})
	if err != nil {
		return Preview{}, nil, err
	}
	if err := t.Start(); err != nil {
		return Preview{}, nil, err
	}
	select {
	case <-ctx.Done():
		_ = t.Stop()
		return Preview{}, nil, ctx.Err()
	case err := <-t.NotifyStop():
		if _, readyErr := t.Torrent(); readyErr != nil {
			if err != nil {
				return Preview{}, nil, fmt.Errorf("magnet metadata unavailable: %w", err)
			}
			return Preview{}, nil, errors.New("magnet stopped before metadata arrived")
		}
	case <-t.NotifyMetadata():
	}
	data, err := t.Torrent()
	if err != nil {
		return Preview{}, nil, err
	}
	preview, err := PreviewBytes(data)
	if err != nil {
		return Preview{}, nil, err
	}
	if preview.InfoHash != t.InfoHash().String() {
		return Preview{}, nil, errors.New("magnet metadata info hash mismatch")
	}
	return preview, data, nil
}
