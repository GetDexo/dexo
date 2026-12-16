//go:build !windows

package main

func readWindowsAutostart() (string, bool, error)              { return "", false, nil }
func readWindowsHostRegistration(string) (string, bool, error) { return "", false, nil }
