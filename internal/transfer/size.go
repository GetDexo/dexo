package transfer

import (
	"fmt"
	"os"
)

// verifySize runs before the temporary inode is linked into the destination.
func verifySize(file *os.File, expected *int64) error {
	if expected == nil {
		return nil
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() != *expected {
		return fmt.Errorf("size mismatch: got %d bytes, expected %d", info.Size(), *expected)
	}
	return nil
}
