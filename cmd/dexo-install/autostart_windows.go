//go:build windows

package main

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

const windowsRunKey = `Software\Microsoft\Windows\CurrentVersion\Run`
const windowsRunName = "DexoService"

func verifyWindowsAutostart(target string) error {
	return verifyWindowsAutostartKey(target, windowsRunKey, windowsRunName)
}

func verifyWindowsAutostartKey(target, keyPath, name string) error {
	want, err := windowsRunCommand(target)
	if err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	got, _, err := key.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read Windows autostart entry: %w", err)
	}
	if got != want {
		return errors.New("refusing foreign or modified Windows autostart entry")
	}
	return nil
}

func installWindowsAutostart(target string) error {
	return installWindowsAutostartKey(target, windowsRunKey, windowsRunName)
}

func installWindowsAutostartKey(target, keyPath, name string) error {
	if err := verifyWindowsAutostartKey(target, keyPath, name); err != nil {
		return err
	}
	want, err := windowsRunCommand(target)
	if err != nil {
		return err
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(name, want)
}

func removeWindowsAutostart(target string) error {
	return removeWindowsAutostartKey(target, windowsRunKey, windowsRunName)
}

func removeWindowsAutostartKey(target, keyPath, name string) error {
	if err := verifyWindowsAutostartKey(target, keyPath, name); err != nil {
		return err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	if _, _, err := key.GetStringValue(name); errors.Is(err, registry.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return key.DeleteValue(name)
}
