package torrentadapter

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const ownerTokenSize = 16

func ownerStatePath(stateDir, id string) string {
	return filepath.Join(stateDir, "torrent", id+".owner")
}

func ownerOutputPath(root, id string) string {
	return filepath.Join(root, ".dexo-owner-"+id)
}

// ownership checks both copies of a random per-job marker. A Rain database
// proves that a session started, but not that its original output directory
// is still at the same path after a pause or process restart.
func ownership(stateDir, root, id string) (owned, marked bool, err error) {
	state, statePresent, err := readOwnerToken(ownerStatePath(stateDir, id))
	if err != nil {
		return false, true, err
	}
	output, outputPresent, err := readOwnerToken(ownerOutputPath(root, id))
	if err != nil {
		return false, true, err
	}
	if !statePresent && !outputPresent {
		return false, false, nil
	}
	if !statePresent || !outputPresent || subtle.ConstantTimeCompare(state, output) != 1 {
		return false, true, errors.New("torrent output ownership marker does not match private state")
	}
	return true, true, nil
}

func readOwnerToken(path string) ([]byte, bool, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !st.Mode().IsRegular() || st.Size() != ownerTokenSize*2 {
		return nil, true, fmt.Errorf("invalid torrent output ownership marker %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, true, err
	}
	if len(data) != ownerTokenSize*2 {
		return nil, true, fmt.Errorf("invalid torrent output ownership marker %s", path)
	}
	if _, err := hex.DecodeString(string(data)); err != nil {
		return nil, true, fmt.Errorf("invalid torrent output ownership marker %s", path)
	}
	return data, true, nil
}

func createOwnership(stateDir, root, id string) error {
	var random [ownerTokenSize]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	token := []byte(hex.EncodeToString(random[:]))
	outputPath := ownerOutputPath(root, id)
	if err := writeOwnerToken(outputPath, token); err != nil {
		return err
	}
	if err := writeOwnerToken(ownerStatePath(stateDir, id), token); err != nil {
		_ = os.Remove(outputPath)
		return err
	}
	return nil
}

func writeOwnerToken(path string, token []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(token)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	return nil
}

func clearOwnership(stateDir, root, id string) error {
	if err := os.Remove(ownerOutputPath(root, id)); err != nil {
		return err
	}
	return os.Remove(ownerStatePath(stateDir, id))
}

// ReleaseHistoryOwnership keeps a failed job's downloaded output while
// removing its private marker when the user deletes the job from history.
func ReleaseHistoryOwnership(stateDir, id, dir string) {
	root := filepath.Join(dir, id)
	owned, _, _ := ownership(stateDir, root, id)
	if owned {
		_ = os.Remove(ownerOutputPath(root, id))
	}
	_ = os.Remove(ownerStatePath(stateDir, id))
}
