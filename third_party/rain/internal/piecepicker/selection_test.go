package piecepicker

import (
	"reflect"
	"testing"

	"github.com/cenkalti/rain/v2/internal/piece"
)

func TestWantedPiecesLimitWebseedGaps(t *testing.T) {
	pieces := []piece.Piece{{Index: 0}, {Index: 1}, {Index: 2}, {Index: 3}, {Index: 4}}
	picker := New(pieces, 1, nil)
	picker.maxWebseedPieces = 10
	picker.SetWanted([]bool{false, true, true, false, true})
	if gaps := picker.findGaps(); !reflect.DeepEqual(gaps, []Range{{Begin: 1, End: 3}, {Begin: 4, End: 5}}) {
		t.Fatalf("webseed gaps include unselected pieces: %v", gaps)
	}
}
