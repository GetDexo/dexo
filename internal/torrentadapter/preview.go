package torrentadapter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/GetDexo/dexo/internal/torrentselect"
	"github.com/cenkalti/rain/v2/torrent"
)

// Preview describes an offline, local .torrent file without opening a network session.
type Preview struct {
	InfoHash    string               `json:"info_hash"`
	PieceLength uint32               `json:"piece_length"`
	Files       []torrentselect.File `json:"files"`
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
	meta, err := torrent.InspectMetaInfo(f)
	if err != nil {
		return Preview{}, err
	}
	files := make([]torrentselect.File, len(meta.Files))
	for i, file := range meta.Files {
		if file.Padding {
			return Preview{}, errors.New("selective preview does not support padding files")
		}
		files[i] = torrentselect.File{Path: filepath.ToSlash(file.Path), Length: file.Length}
	}
	if _, err := torrentselect.Build(files, int64(meta.PieceLength), nil); err != nil {
		return Preview{}, err
	}
	return Preview{InfoHash: meta.InfoHash.String(), PieceLength: meta.PieceLength, Files: files}, nil
}
