//go:build !windows

package main

import (
	"errors"
	"fmt"
	"syscall"
	"time"
)

func parentWaiter(pid int) (func() error, error) {
	if err := syscall.Kill(pid, 0); err != nil && !errors.Is(err, syscall.EPERM) {
		return nil, fmt.Errorf("update parent is not running: %w", err)
	}
	return func() error {
		deadline := time.Now().Add(90 * time.Second)
		for time.Now().Before(deadline) {
			err := syscall.Kill(pid, 0)
			if errors.Is(err, syscall.ESRCH) {
				return nil
			}
			if err != nil && !errors.Is(err, syscall.EPERM) {
				return err
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("timed out waiting for update parent to exit")
	}, nil
}
