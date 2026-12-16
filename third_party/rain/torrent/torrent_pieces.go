package torrent

import (
	"time"

	"github.com/cenkalti/rain/v2/internal/handshaker/outgoinghandshaker"
)

func (t *torrent) writeBitfield() error {
	err := t.session.resumer.WriteBitfield(t.id, t.bitfield.Bytes())
	if err != nil {
		t.log.Errorf("cannot write bitfield to resume db: %s", err)
	}
	return err
}

func (t *torrent) checkCompletion() bool {
	if t.selectionCompleteC == nil {
		if t.completed {
			return true
		}
		if !t.bitfield.All() {
			return false
		}
		t.completed = true
		close(t.completeC)
	} else {
		if t.selectionCompleted {
			return true
		}
		for i, wanted := range t.wantedPieces {
			if wanted && !t.bitfield.Test(uint32(i)) {
				return false
			}
		}
		// A selected subset is not a complete seed. Keep Rain's full-torrent
		// complete channel open so tracker announcers cannot claim completion.
		t.selectionCompleted = true
		close(t.selectionCompleteC)
	}
	for h := range t.outgoingHandshakers {
		h.Close()
	}
	t.outgoingHandshakers = make(map[*outgoinghandshaker.OutgoingHandshaker]struct{})
	for _, src := range t.webseedSources {
		t.closeWebseedDownloader(src)
	}
	for pe := range t.peers {
		if !pe.PeerInterested {
			t.closePeer(pe)
		}
	}
	t.addrList.Reset()
	for _, pd := range t.pieceDownloaders {
		t.closePieceDownloader(pd)
		pd.CancelPending()
	}
	t.piecePicker = nil
	if t.selectionCompleteC == nil {
		t.updateSeedDuration(time.Now())
	}
	if !t.completeCmdRun && len(t.session.config.OnCompleteCmd) > 0 {
		go t.session.runOnCompleteCmd(t)
		t.completeCmdRun = true
		err := t.session.resumer.WriteCompleteCmdRun(t.id)
		if err != nil {
			t.stop(err)
		}
	}
	return true
}
