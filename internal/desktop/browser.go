// Package desktop opens Dexo's existing local UI in an app-style browser window.
// It does not embed a second webview or start a separate download engine.
package desktop

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

type browserCommand struct {
	path string
	args []string
}

// OpenWindow returns false when no supported app-window browser is installed.
// A caller can then open the URL with the normal default-browser path.
func OpenWindow(url string) (bool, error) {
	command, ok := findBrowser(runtime.GOOS, url, os.Getenv, exec.LookPath, regularFile)
	if !ok {
		return false, nil
	}
	cmd := exec.Command(command.path, command.args...)
	if err := cmd.Start(); err != nil {
		return false, err
	}
	return true, cmd.Process.Release()
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func findBrowser(goos, url string, getenv func(string) string, lookPath func(string) (string, error), isFile func(string) bool) (browserCommand, bool) {
	if url == "" {
		return browserCommand{}, false
	}
	args := []string{"--app=" + url}
	var paths, names []string
	switch goos {
	case "darwin":
		for _, base := range []string{"/Applications", filepath.Join(getenv("HOME"), "Applications")} {
			if base == "Applications" {
				continue
			}
			for _, app := range []string{"Google Chrome", "Microsoft Edge", "Chromium"} {
				paths = append(paths, filepath.Join(base, app+".app", "Contents", "MacOS", app))
			}
		}
	case "windows":
		for _, base := range []string{getenv("ProgramFiles(x86)"), getenv("ProgramFiles"), getenv("LOCALAPPDATA")} {
			if base == "" {
				continue
			}
			paths = append(paths,
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
		}
		names = []string{"msedge.exe", "chrome.exe", "chromium.exe"}
	case "linux":
		names = []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"}
	default:
		return browserCommand{}, false
	}
	for _, candidate := range paths {
		if isFile(candidate) {
			return browserCommand{path: candidate, args: args}, true
		}
	}
	for _, name := range names {
		path, err := lookPath(name)
		if err == nil && isFile(path) {
			return browserCommand{path: path, args: args}, true
		}
	}
	return browserCommand{}, false
}

var ErrMissingCLI = errors.New("dxo must be next to dexo-desktop")

// CLICommand locates the installed CLI beside the desktop launcher.
func CLICommand(launcher, goos string) (string, []string, error) {
	name := "dxo"
	if goos == "windows" {
		name += ".exe"
	}
	path := filepath.Join(filepath.Dir(launcher), name)
	if !regularFile(path) {
		return "", nil, ErrMissingCLI
	}
	return path, []string{"ui", "-window"}, nil
}
