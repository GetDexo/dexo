package torrentselect

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestSharedBoundaryPieces(t *testing.T) {
	files := []File{{"top/a.bin", 3}, {"top/b.bin", 4}, {"top/c.bin", 3}}
	plan, err := Build(files, 4, []string{"top/b.bin"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Selected, []bool{false, true, false}) || !reflect.DeepEqual(plan.Wanted, []bool{true, true, false}) {
		t.Fatalf("wrong selected files or pieces: %+v", plan)
	}
	if plan.SelectedBytes != 4 || plan.WantedBytes != 8 || plan.TotalBytes != 10 {
		t.Fatalf("wrong byte accounting: %+v", plan)
	}
	// The last selected file shares piece 1 with b and uses the short final piece.
	last, err := Build(files, 4, []string{"top/c.bin"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(last.Wanted, []bool{false, true, true}) || last.WantedBytes != 6 {
		t.Fatalf("wrong last-file plan: %+v", last)
	}
}

func TestPaddingPreservesPieceOffsetsWithoutBeingSelectable(t *testing.T) {
	files := []File{{"bundle/first.bin", 3}, {"bundle/.pad/1", 1}, {"bundle/last.bin", 4}}
	padding := []bool{false, true, false}
	plan, err := BuildWithPadding(files, padding, 4, []string{"bundle/last.bin"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Selected, []bool{false, false, true}) || !reflect.DeepEqual(plan.Wanted, []bool{false, true}) || plan.SelectedBytes != 4 || plan.WantedBytes != 4 || plan.TotalBytes != 8 {
		t.Fatalf("wrong padding-aware plan: %+v", plan)
	}
	full, err := BuildWithPadding(files, padding, 4, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(full.Selected, []bool{true, false, true}) || !reflect.DeepEqual(full.Wanted, []bool{true, true}) {
		t.Fatalf("full selection included padding: %+v", full)
	}
	if _, err := BuildWithPadding(files, padding, 4, []string{"bundle/.pad/1"}); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Fatalf("selected padding file: %v", err)
	}
	if _, err := BuildWithPadding(files, []bool{false}, 4, nil); err == nil || !strings.Contains(err.Error(), "padding layout") {
		t.Fatalf("accepted mismatched padding flags: %v", err)
	}
	if _, err := BuildWithPadding([]File{{"bundle/.pad/0", 4}}, []bool{true}, 4, nil); err == nil || !strings.Contains(err.Error(), "no selectable") {
		t.Fatalf("accepted padding-only torrent: %v", err)
	}
}

func TestNilMeansFullTorrentButExplicitEmptyIsRejected(t *testing.T) {
	files := []File{{"a", 3}, {"b", 4}, {"c", 3}}
	full, err := Build(files, 4, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(full.Selected, []bool{true, true, true}) || !reflect.DeepEqual(full.Wanted, []bool{true, true, true}) || full.WantedBytes != 10 {
		t.Fatalf("wrong full-torrent default: %+v", full)
	}
	if _, err := Build(files, 4, []string{}); err == nil {
		t.Fatal("explicit empty selection accepted")
	}
}

func TestSelectionAndLayoutValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		files    []File
		selected []string
		want     string
	}{
		{"unknown", []File{{"a", 1}}, []string{"b"}, "absent"},
		{"duplicate selection", []File{{"a", 1}}, []string{"a", "a"}, "more than once"},
		{"duplicate metadata", []File{{"a", 1}, {"a", 1}}, nil, "duplicate"},
		{"case collision", []File{{"A", 1}, {"a", 1}}, nil, "collides"},
		{"file before directory", []File{{"a", 1}, {"a/b", 1}}, nil, "file and directory"},
		{"directory before file", []File{{"a/b", 1}, {"a", 1}}, nil, "file and directory"},
		{"folded file before directory", []File{{"A", 1}, {"a/b", 1}}, nil, "file and directory"},
		{"folded directory before file", []File{{"A/b", 1}, {"a", 1}}, nil, "file and directory"},
		{"nested file before directory", []File{{"a/b", 1}, {"a/b/c", 1}}, nil, "file and directory"},
		{"traversal", []File{{"a/../b", 1}}, nil, "unsafe"},
		{"absolute", []File{{"/tmp/x", 1}}, nil, "unsafe"},
		{"backslash", []File{{"..\\secret", 1}}, nil, "unsafe"},
		{"windows drive", []File{{"C:/secret", 1}}, nil, "unsafe"},
		{"windows device", []File{{"CON.txt", 1}}, nil, "unsafe"},
		{"trailing dot", []File{{"a.", 1}}, nil, "unsafe"},
		{"negative", []File{{"a", -1}}, nil, "invalid length"},
		{"overflow", []File{{"a", math.MaxInt64}, {"b", 1}}, nil, "invalid length"},
		{"empty payload", []File{{"a", 0}}, nil, "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Build(tc.files, 4, tc.selected)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPieceLimitAndZeroLengthFile(t *testing.T) {
	if _, err := Build([]File{{"large", maxPieces + 1}}, 1, nil); err == nil {
		t.Fatal("accepted layout beyond Rain's default piece limit")
	}
	plan, err := Build([]File{{"empty", 0}, {"payload", 1}}, 1, []string{"empty"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.SelectedBytes != 0 || plan.WantedBytes != 0 || plan.Wanted[0] {
		t.Fatalf("zero-length selection requested payload: %+v", plan)
	}
}
