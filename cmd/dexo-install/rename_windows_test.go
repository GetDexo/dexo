//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRetryWindowsRenameTransientAccessDenied(t *testing.T) {
	tries, waits := 0, 0
	err := retryWindowsRename(func() error {
		tries++
		if tries < 3 {
			return &os.LinkError{Op: "rename", Old: "old", New: "new", Err: syscall.Errno(5)}
		}
		return nil
	}, func(delay time.Duration) {
		waits++
		if delay != 100*time.Millisecond {
			t.Fatalf("delay = %s", delay)
		}
	})
	if err != nil || tries != 3 || waits != 2 {
		t.Fatalf("err=%v, tries=%d, waits=%d", err, tries, waits)
	}
}

func TestRetryWindowsRenameDoesNotRetryOtherErrors(t *testing.T) {
	tries := 0
	want := fmt.Errorf("full: %w", syscall.Errno(112))
	err := retryWindowsRename(func() error { tries++; return want }, func(time.Duration) { t.Fatal("unexpected delay") })
	if !errors.Is(err, syscall.Errno(112)) || tries != 1 {
		t.Fatalf("err=%v, tries=%d", err, tries)
	}
}

func TestRetryWindowsRenameBounded(t *testing.T) {
	tries, waits := 0, 0
	err := retryWindowsRename(func() error { tries++; return syscall.Errno(32) }, func(time.Duration) { waits++ })
	if !errors.Is(err, syscall.Errno(32)) || tries != 51 || waits != 50 {
		t.Fatalf("err=%v, tries=%d, waits=%d", err, tries, waits)
	}
}

func TestRenameInstallPathWaitsForDirectoryHandle(t *testing.T) {
	root := t.TempDir()
	from, to := filepath.Join(root, "installed"), filepath.Join(root, "backup")
	if err := os.Mkdir(from, 0700); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(from)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = windows.CloseHandle(handle)
		close(released)
	}()
	if err := renameInstallPath(from, to); err != nil {
		<-released
		t.Fatal(err)
	}
	<-released
	if _, err := os.Stat(to); err != nil {
		t.Fatalf("directory not moved after lock release: %v", err)
	}
}
