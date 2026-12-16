//go:build !windows

package main

import "errors"

func verifyWindowsAutostart(string) error {
	return errors.New("Windows autostart is unavailable on this platform")
}
func installWindowsAutostart(string) error {
	return errors.New("Windows autostart is unavailable on this platform")
}
func removeWindowsAutostart(string) error {
	return errors.New("Windows autostart is unavailable on this platform")
}
