// Package torrentselect plans the pieces required by a fixed set of files in
// a BitTorrent v1 payload.
package torrentselect

import (
	"errors"
	"fmt"
	"math"
	"path"
	"strings"
)

const maxPieces = 64 << 10 // Rain v2.2.1's default MaxPieces.

type File struct {
	Path   string
	Length int64
}

// Plan describes the complete payload layout and the selected piece set.
// Wanted is in torrent piece order; a selected file can require bytes from a
// neighboring unselected file when both occupy the same hashed piece.
type Plan struct {
	Files         []File
	Selected      []bool
	Wanted        []bool
	SelectedBytes int64
	WantedBytes   int64
	TotalBytes    int64
	PieceLength   int64
}

// Build validates the complete v1 file layout and returns a deterministic
// piece plan. nil selectedPaths means all files; an explicit empty slice is
// invalid, so a caller cannot accidentally turn a subset into "all files".
func Build(files []File, pieceLength int64, selectedPaths []string) (Plan, error) {
	return BuildWithPadding(files, nil, pieceLength, selectedPaths)
}

// BuildWithPadding retains padding files in the v1 byte layout, but never
// exposes them as selectable files. The padding slice is parallel to files;
// nil means that no file is padding.
func BuildWithPadding(files []File, padding []bool, pieceLength int64, selectedPaths []string) (Plan, error) {
	if len(files) == 0 || pieceLength <= 0 {
		return Plan{}, errors.New("torrent files and positive piece length are required")
	}
	if padding != nil && len(padding) != len(files) {
		return Plan{}, errors.New("torrent padding layout does not match files")
	}
	if selectedPaths != nil && len(selectedPaths) == 0 {
		return Plan{}, errors.New("selected file list is empty")
	}
	lookup := make(map[string]int, len(files))
	caseFolded := make(map[string]string, len(files))
	directories := make(map[string]string, len(files))
	var total int64
	for i, file := range files {
		if err := validatePath(file.Path); err != nil {
			return Plan{}, fmt.Errorf("torrent file %d: %w", i, err)
		}
		if file.Length < 0 || file.Length > math.MaxInt64-total {
			return Plan{}, fmt.Errorf("torrent file %q has invalid length", file.Path)
		}
		if _, exists := lookup[file.Path]; exists {
			return Plan{}, fmt.Errorf("duplicate torrent file %q", file.Path)
		}
		folded := strings.ToLower(file.Path)
		if previous, exists := caseFolded[folded]; exists {
			return Plan{}, fmt.Errorf("torrent file %q collides with %q on case-insensitive filesystems", file.Path, previous)
		}
		if previous, exists := directories[folded]; exists {
			return Plan{}, fmt.Errorf("torrent file %q conflicts with %q as file and directory", file.Path, previous)
		}
		for slash := strings.IndexByte(folded, '/'); slash >= 0; {
			prefix := folded[:slash]
			if previous, exists := caseFolded[prefix]; exists {
				return Plan{}, fmt.Errorf("torrent file %q conflicts with %q as file and directory", file.Path, previous)
			}
			if next := strings.IndexByte(folded[slash+1:], '/'); next >= 0 {
				slash += next + 1
			} else {
				break
			}
		}
		for slash := strings.IndexByte(folded, '/'); slash >= 0; {
			directories[folded[:slash]] = file.Path
			if next := strings.IndexByte(folded[slash+1:], '/'); next >= 0 {
				slash += next + 1
			} else {
				break
			}
		}
		if padding == nil || !padding[i] {
			lookup[file.Path] = i
		}
		caseFolded[folded] = file.Path
		total += file.Length
	}
	if total == 0 {
		return Plan{}, errors.New("torrent payload is empty")
	}
	count := 1 + (total-1)/pieceLength
	if count > maxPieces {
		return Plan{}, fmt.Errorf("torrent has %d pieces; maximum is %d", count, maxPieces)
	}
	plan := Plan{Files: append([]File(nil), files...), Selected: make([]bool, len(files)), Wanted: make([]bool, int(count)), TotalBytes: total, PieceLength: pieceLength}
	if selectedPaths == nil {
		for i := range plan.Selected {
			plan.Selected[i] = padding == nil || !padding[i]
		}
	} else {
		for _, name := range selectedPaths {
			i, exists := lookup[name]
			if !exists {
				return Plan{}, fmt.Errorf("selected file %q is absent from torrent", name)
			}
			if plan.Selected[i] {
				return Plan{}, fmt.Errorf("selected file %q appears more than once", name)
			}
			plan.Selected[i] = true
		}
	}
	var anySelected bool
	for _, selected := range plan.Selected {
		anySelected = anySelected || selected
	}
	if !anySelected {
		return Plan{}, errors.New("torrent has no selectable files")
	}
	var offset int64
	for i, file := range files {
		if plan.Selected[i] {
			plan.SelectedBytes += file.Length
			if file.Length > 0 {
				first := offset / pieceLength
				last := (offset + file.Length - 1) / pieceLength
				for piece := first; piece <= last; piece++ {
					plan.Wanted[piece] = true
				}
			}
		}
		offset += file.Length
	}
	for i, wanted := range plan.Wanted {
		if !wanted {
			continue
		}
		length := pieceLength
		if remaining := total - int64(i)*pieceLength; remaining < length {
			length = remaining
		}
		plan.WantedBytes += length
	}
	return plan, nil
}

func validatePath(name string) error {
	if name == "" || strings.ContainsAny(name, "\\\x00:") || strings.HasPrefix(name, "/") || path.Clean(name) != name {
		return fmt.Errorf("unsafe torrent path %q", name)
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || component == "." || component == ".." || strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ") {
			return fmt.Errorf("unsafe torrent path %q", name)
		}
		base := strings.ToUpper(strings.SplitN(component, ".", 2)[0])
		if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9' {
			return fmt.Errorf("unsafe torrent path %q", name)
		}
	}
	return nil
}
