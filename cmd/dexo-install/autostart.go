package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type autostartFile struct {
	path string
	data []byte
}

func autostartSpec(target, home, goos string) (autostartFile, error) {
	if !filepath.IsAbs(target) || hasControlPath(target) {
		return autostartFile{}, errors.New("autostart executable path must be absolute and contain no control characters")
	}
	exe := filepath.Join(target, "dxo")
	var spec autostartFile
	switch goos {
	case "darwin":
		var escaped bytes.Buffer
		if err := xml.EscapeText(&escaped, []byte(exe)); err != nil {
			return autostartFile{}, err
		}
		spec.path = filepath.Join(home, "Library", "LaunchAgents", "net.getdexo.service.plist")
		spec.data = []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>net.getdexo.service</string>
<key>ProgramArguments</key><array><string>` + escaped.String() + `</string><string>serve</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`)
	case "linux":
		base := os.Getenv("XDG_CONFIG_HOME")
		if base == "" {
			base = filepath.Join(home, ".config")
		}
		if !filepath.IsAbs(base) {
			return autostartFile{}, errors.New("XDG_CONFIG_HOME must be absolute")
		}
		quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`", `%`, `%%`).Replace(exe)
		spec.path = filepath.Join(base, "autostart", "net.getdexo.service.desktop")
		spec.data = []byte("[Desktop Entry]\nType=Application\nName=Dexo background service\nExec=\"" + quoted + "\" serve\nTerminal=false\nNoDisplay=true\n")
	default:
		return autostartFile{}, errors.New("unsupported autostart file platform")
	}
	if pathWithin(target, spec.path) || pathWithin(spec.path, target) {
		return autostartFile{}, errors.New("autostart entry and installation directory must be separate")
	}
	return spec, nil
}

func autostartFor(target, goos string) (autostartFile, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return autostartFile{}, err
	}
	return autostartSpec(target, home, goos)
}

func verifyAutostart(target, goos string) error {
	if goos == "windows" {
		return verifyWindowsAutostart(target)
	}
	spec, err := autostartFor(target, goos)
	if err != nil {
		return err
	}
	info, err := os.Lstat(spec.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(len(spec.data)) {
		return fmt.Errorf("refusing foreign autostart entry %s", spec.path)
	}
	got, err := os.ReadFile(spec.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, spec.data) {
		return fmt.Errorf("refusing modified autostart entry %s", spec.path)
	}
	return nil
}

func installAutostart(target, goos string) error {
	if err := verifyAutostart(target, goos); err != nil {
		return err
	}
	if goos == "windows" {
		return installWindowsAutostart(target)
	}
	spec, err := autostartFor(target, goos)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(spec.path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(spec.path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(spec.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(spec.data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(spec.path)
		return errors.Join(writeErr, closeErr)
	}
	return nil
}

func removeAutostart(target, goos string) error {
	if err := verifyAutostart(target, goos); err != nil {
		return err
	}
	if goos == "windows" {
		return removeWindowsAutostart(target)
	}
	spec, err := autostartFor(target, goos)
	if err != nil {
		return err
	}
	if err := os.Remove(spec.path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else {
		return err
	}
}

func windowsRunCommand(target string) (string, error) {
	if !filepath.IsAbs(target) || hasControlPath(target) || strings.Contains(target, `"`) {
		return "", errors.New("Windows autostart executable path must be absolute and contain no quotes or control characters")
	}
	return `"` + filepath.Join(target, "dxo.exe") + `" serve`, nil
}

func hasControlPath(path string) bool {
	for _, char := range path {
		if char < 0x20 || char == 0x7f {
			return true
		}
	}
	return false
}
