//go:build windows

package main

import (
	"errors"
	"os"
	"time"
)

func parentWaiter(pid int) (func() error, error) {
	process, err := os.FindProcess(pid)
	if err != nil {
		return nil, err
	}
	return func() error {
		done := make(chan error, 1)
		go func() {
			_, err := process.Wait()
			done <- err
		}()
		select {
		case err := <-done:
			return err
		case <-time.After(90 * time.Second):
			_ = process.Release()
			return errors.New("timed out waiting for update parent to exit")
		}
	}, nil
}
