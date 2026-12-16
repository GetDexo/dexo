//go:build windows

package main

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

func readRegistryString(path, name string) (string, bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func readWindowsAutostart() (string, bool, error) {
	return readRegistryString(windowsRunKey, windowsRunName)
}

func readWindowsHostRegistration(browser string) (string, bool, error) {
	root := map[string]string{"chrome": `Google\Chrome`, "edge": `Microsoft\Edge`, "firefox": `Mozilla`}[browser]
	return readRegistryString(`Software\`+root+`\NativeMessagingHosts\net.getdexo.bridge`, "")
}
