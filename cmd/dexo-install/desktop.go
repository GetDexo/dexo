package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Dexo.icns is generated from the light-theme Safari app icon set with iconutil.
// Embedding it lets preflight verify the app wrapper before the install exists.
//
//go:embed assets/Dexo.icns
var desktopAppIcon []byte

type desktopLauncher struct {
	path  string
	files map[string][]byte // Empty relative path means the launcher is one file.
}

const macIconPlistEntry = "<key>CFBundleIconFile</key><string>Dexo.icns</string>\n"

func legacyMacDesktopLauncher(current desktopLauncher) desktopLauncher {
	files := make(map[string][]byte, len(current.files)-1)
	for rel, data := range current.files {
		if rel == "Contents/Resources/Dexo.icns" {
			continue
		}
		if rel == "Contents/Info.plist" {
			data = []byte(strings.Replace(string(data), macIconPlistEntry, "", 1))
		}
		files[rel] = data
	}
	return desktopLauncher{path: current.path, files: files}
}

func launcherFor(target, home, goos string) (desktopLauncher, error) {
	if strings.ContainsAny(target, "\r\n\x00") {
		return desktopLauncher{}, errors.New("desktop launcher path contains a control character")
	}
	executable := filepath.Join(target, "dexo-desktop")
	switch goos {
	case "darwin":
		wrapper := "#!/bin/sh\nexec '" + strings.ReplaceAll(executable, "'", "'\\''") + "' \"$@\"\n"
		plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>net.getdexo.desktop</string>
<key>CFBundleName</key><string>Dexo</string>
<key>CFBundleDisplayName</key><string>Dexo</string>
<key>CFBundleExecutable</key><string>Dexo</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>
`
		plist = strings.Replace(plist, "</dict>", macIconPlistEntry+"</dict>", 1)
		return desktopLauncher{path: filepath.Join(home, "Applications", "Dexo.app"), files: map[string][]byte{
			"Contents/Info.plist":          []byte(plist),
			"Contents/MacOS/Dexo":          []byte(wrapper),
			"Contents/Resources/Dexo.icns": desktopAppIcon,
		}}, nil
	case "linux":
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		if !filepath.IsAbs(base) {
			return desktopLauncher{}, errors.New("XDG_DATA_HOME must be absolute")
		}
		// Desktop Entry Exec uses double quotes, with reserved characters escaped.
		quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`", `%`, `%%`).Replace(executable)
		// The packaged toolbar art uses the same light-theme colors as the website.
		icon := strings.ReplaceAll(filepath.Join(target, "extensions", "chromium", "icons", "dexo-128.png"), `\`, `\\`)
		content := "[Desktop Entry]\nType=Application\nName=Dexo\nComment=Download manager\nExec=\"" + quoted + "\"\nIcon=" + icon + "\nTerminal=false\nCategories=Network;FileTransfer;\n"
		return desktopLauncher{path: filepath.Join(base, "applications", "dexo.desktop"), files: map[string][]byte{"": []byte(content)}}, nil
	case "windows":
		base := os.Getenv("APPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Roaming")
		}
		if !filepath.IsAbs(base) {
			return desktopLauncher{}, errors.New("APPDATA must be absolute")
		}
		return desktopLauncher{path: filepath.Join(base, "Microsoft", "Windows", "Start Menu", "Programs", "Dexo.lnk")}, nil
	default:
		return desktopLauncher{}, errors.New("unsupported desktop launcher platform")
	}
}

func desktopSpec(target, goos string) (desktopLauncher, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return desktopLauncher{}, err
	}
	spec, err := launcherFor(target, home, goos)
	if err != nil {
		return desktopLauncher{}, err
	}
	checkTarget, checkLauncher := target, spec.path
	if goos == "windows" {
		checkTarget, checkLauncher = strings.ToLower(target), strings.ToLower(spec.path)
	}
	if pathWithin(checkTarget, checkLauncher) || pathWithin(checkLauncher, checkTarget) {
		return desktopLauncher{}, errors.New("desktop launcher and installation directory must be separate")
	}
	return spec, nil
}

func pathWithin(path, parent string) bool {
	path, parent = filepath.Clean(path), filepath.Clean(parent)
	return path == parent || strings.HasPrefix(path, parent+string(os.PathSeparator))
}

// An absent launcher is available. An existing launcher must match exactly,
// including its file inventory, before install, upgrade, or removal.
func verifyDesktopLauncher(target, goos string) error {
	spec, err := desktopSpec(target, goos)
	if err != nil {
		return err
	}
	if goos == "windows" {
		return verifyWindowsShortcut(target, spec.path)
	}
	err = verifyDesktopLauncherFiles(spec)
	if err == nil {
		return nil
	}
	if goos == "darwin" && verifyDesktopLauncherFiles(legacyMacDesktopLauncher(spec)) == nil {
		return nil
	}
	return err
}

func verifyDesktopLauncherFiles(spec desktopLauncher) error {
	info, err := os.Lstat(spec.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, single := spec.files[""]; single {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing foreign desktop launcher %s", spec.path)
		}
		data, err := os.ReadFile(spec.path)
		if err != nil {
			return err
		}
		if string(data) != string(spec.files[""]) {
			return fmt.Errorf("refusing modified desktop launcher %s", spec.path)
		}
		return nil
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing foreign desktop launcher %s", spec.path)
	}
	seen := make(map[string]bool)
	err = filepath.WalkDir(spec.path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(spec.path, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		want, ok := spec.files[rel]
		if !ok || !entry.Type().IsRegular() {
			return fmt.Errorf("refusing foreign desktop launcher file %s", path)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(got) != string(want) {
			return fmt.Errorf("refusing modified desktop launcher file %s", path)
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		return err
	}
	if len(seen) != len(spec.files) {
		return fmt.Errorf("incomplete desktop launcher %s", spec.path)
	}
	return nil
}

func installDesktopLauncher(target, goos string) error {
	if err := verifyDesktopLauncher(target, goos); err != nil {
		return err
	}
	spec, err := desktopSpec(target, goos)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(spec.path); err == nil {
		if goos == "windows" {
			return createWindowsShortcut(spec.path, filepath.Join(target, "dexo-desktop.exe"), true)
		}
		if goos != "darwin" || verifyDesktopLauncherFiles(spec) == nil {
			return nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(spec.path), 0700); err != nil {
		return err
	}
	if goos == "windows" {
		return createWindowsShortcut(spec.path, filepath.Join(target, "dexo-desktop.exe"), false)
	}
	if data, single := spec.files[""]; single {
		file, err := os.CreateTemp(filepath.Dir(spec.path), ".dexo-desktop-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		if _, err := file.Write(data); err != nil {
			file.Close()
			return err
		}
		if err := file.Chmod(0600); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		return os.Rename(file.Name(), spec.path)
	}
	stage, err := os.MkdirTemp(filepath.Dir(spec.path), ".dexo-app-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for rel, data := range spec.files {
		path := filepath.Join(stage, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		mode := os.FileMode(0600)
		if strings.HasPrefix(rel, "Contents/MacOS/") {
			mode = 0700
		}
		if err := os.WriteFile(path, data, mode); err != nil {
			return err
		}
	}
	if goos != "darwin" {
		return os.Rename(stage, spec.path)
	}
	if _, err := os.Lstat(spec.path); errors.Is(err, os.ErrNotExist) {
		return os.Rename(stage, spec.path)
	} else if err != nil {
		return err
	}
	backup, err := os.MkdirTemp(filepath.Dir(spec.path), ".dexo-legacy-app-*")
	if err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := os.Rename(spec.path, backup); err != nil {
		return err
	}
	if err := os.Rename(stage, spec.path); err != nil {
		if restoreErr := os.Rename(backup, spec.path); restoreErr != nil {
			return fmt.Errorf("replace legacy app: %w; old app remains at %s; restore failed: %v", err, backup, restoreErr)
		}
		return err
	}
	return os.RemoveAll(backup)
}

func removeDesktopLauncher(target, goos string) error {
	if err := verifyDesktopLauncher(target, goos); err != nil {
		return err
	}
	spec, err := desktopSpec(target, goos)
	if err != nil {
		return err
	}
	return os.RemoveAll(spec.path)
}
