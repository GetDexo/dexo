package torrent

import (
	"io"

	"github.com/cenkalti/rain/v2/internal/metainfo"
)

// InspectedFile describes a metainfo file without starting a torrent session.
type InspectedFile struct {
	Path    string
	Length  int64
	Padding bool
}

// InspectedMeta is a metadata-only view of a local .torrent file.
type InspectedMeta struct {
	InfoHash    InfoHash
	PieceLength uint32
	Files       []InspectedFile
}

// InspectMetaInfo parses a bounded reader using the same metainfo parser as AddTorrent.
// The caller must enforce a size limit on the supplied reader.
func InspectMetaInfo(r io.Reader) (InspectedMeta, error) {
	meta, err := metainfo.New(r)
	if err != nil {
		return InspectedMeta{}, err
	}
	result := InspectedMeta{PieceLength: meta.Info.PieceLength, Files: make([]InspectedFile, len(meta.Info.Files))}
	copy(result.InfoHash[:], meta.Info.Hash[:])
	for i, f := range meta.Info.Files {
		result.Files[i] = InspectedFile{Path: f.Path, Length: f.Length, Padding: f.Padding}
	}
	return result, nil
}
