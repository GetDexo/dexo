//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
	"time"
)

// Windows may briefly retain an executable or scan a just-written file after
// the parent process exits. Only retry sharing/access errors; an unrelated
// filesystem failure should still fail immediately and preserve the backup.
func renameInstallPath(from, to string) error {
	return retryWindowsRename(func() error { return os.Rename(from, to) }, time.Sleep)
}

func retryWindowsRename(rename func() error, sleep func(time.Duration)) error {
	const attempts = 51 // initial try plus five seconds of 100 ms delays
	for attempt := 0; attempt < attempts; attempt++ {
		err := rename()
		if err == nil || !transientWindowsRenameError(err) || attempt == attempts-1 {
			return err
		}
		sleep(100 * time.Millisecond)
	}
	panic("unreachable")
}

func transientWindowsRenameError(err error) bool {
	var code syscall.Errno
	return errors.As(err, &code) && (code == syscall.Errno(5) || code == syscall.Errno(32))
}
