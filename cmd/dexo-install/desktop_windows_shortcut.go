package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// PowerShell source is fixed. User-controlled paths are passed only through
// environment variables, never interpolated into the script or command line.
const createShortcutScript = `$ErrorActionPreference = 'Stop'
$shell = New-Object -ComObject WScript.Shell
$link = $shell.CreateShortcut($env:DEXO_SHORTCUT_PATH)
$link.TargetPath = $env:DEXO_SHORTCUT_TARGET
$link.Arguments = ''
$link.WorkingDirectory = [System.IO.Path]::GetDirectoryName($env:DEXO_SHORTCUT_TARGET)
$link.Description = 'Dexo download manager'
$link.IconLocation = $env:DEXO_SHORTCUT_ICON
$link.Save()
$check = $shell.CreateShortcut($env:DEXO_SHORTCUT_PATH)
if ($check.Arguments -ne '' -or $check.Description -ne 'Dexo download manager') { throw 'created shortcut properties do not match' }
[pscustomobject]@{ Target = $check.TargetPath; Icon = $check.IconLocation } | ConvertTo-Json -Compress
`

type shortcutProperties struct {
	Target string `json:"Target"`
	Icon   string `json:"Icon"`
}

func shortcutIconPath(target string) string {
	return filepath.Join(filepath.Dir(target), "assets", "Dexo.ico")
}

func shortcutCommand(path, target string) *exec.Cmd {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", createShortcutScript)
	cmd.Env = append(os.Environ(), "DEXO_SHORTCUT_PATH="+path, "DEXO_SHORTCUT_TARGET="+target, "DEXO_SHORTCUT_ICON="+shortcutIconPath(target))
	return cmd
}

func createWindowsShortcut(path, target string, replace bool) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".dexo-shortcut-*.lnk")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Remove(tempPath); err != nil {
		return err
	}
	defer os.Remove(tempPath)
	output, err := shortcutCommand(tempPath, target).CombinedOutput()
	if err != nil {
		return fmt.Errorf("create Windows shortcut: %s: %w", output, err)
	}
	var properties shortcutProperties
	if err := json.Unmarshal(output, &properties); err != nil {
		return fmt.Errorf("read created shortcut properties: %w", err)
	}
	// WScript may expand an 8.3 short path to its long spelling. Compare file
	// identity for both the executable and the packaged icon.
	if err := verifyShortcutTarget(properties.Target, target); err != nil {
		return err
	}
	if err := verifyShortcutIcon(properties.Icon, shortcutIconPath(target)); err != nil {
		return err
	}
	info, err := os.Lstat(tempPath)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 1<<20 {
		return errors.New("Windows shortcut is not a regular bounded file")
	}
	// Link fails if another shortcut appeared after the ownership preflight.
	if !replace {
		return os.Link(tempPath, path)
	}
	return replaceWindowsShortcut(path, tempPath, target)
}

func replaceWindowsShortcut(path, staged, target string) error {
	if err := verifyWindowsShortcut(filepath.Dir(target), path); err != nil {
		return err
	}
	backupFile, err := os.CreateTemp(filepath.Dir(path), ".dexo-shortcut-old-*.bak")
	if err != nil {
		return err
	}
	backup := backupFile.Name()
	if err := backupFile.Close(); err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}
	if err := os.Rename(path, backup); err != nil {
		return err
	}
	if err := os.Link(staged, path); err != nil {
		if restoreErr := os.Rename(backup, path); restoreErr != nil {
			return fmt.Errorf("install shortcut: %w; old shortcut remains at %s; restore failed: %v", err, backup, restoreErr)
		}
		return err
	}
	// Update the receipt while the verified old shortcut is still available.
	// If writing the receipt fails, restore its matching shortcut.
	if err := recordWindowsShortcutHash(filepath.Dir(target)); err != nil {
		if removeErr := os.Remove(path); removeErr != nil {
			return fmt.Errorf("record shortcut receipt: %w; remove new shortcut: %v; old shortcut remains at %s", err, removeErr, backup)
		}
		if restoreErr := os.Rename(backup, path); restoreErr != nil {
			return fmt.Errorf("record shortcut receipt: %w; old shortcut remains at %s; restore failed: %v", err, backup, restoreErr)
		}
		return fmt.Errorf("record shortcut receipt: %w", err)
	}
	// A cleanup failure does not invalidate the newly installed owned shortcut.
	_ = os.Remove(backup)
	return nil
}

func verifyShortcutTarget(resolved, expectedPath string) error {
	actual, err := os.Stat(resolved)
	if err != nil {
		return fmt.Errorf("shortcut target is unreadable: %w", err)
	}
	expected, err := os.Stat(expectedPath)
	if err != nil {
		return err
	}
	if !os.SameFile(actual, expected) {
		return errors.New("created shortcut points to a different file")
	}
	return nil
}

func verifyShortcutIcon(resolved, expectedPath string) error {
	// Some WScript versions append the zero icon index to an .ico path.
	if _, err := os.Stat(resolved); err != nil {
		if comma := strings.LastIndexByte(resolved, ','); comma >= 0 && strings.TrimSpace(resolved[comma+1:]) == "0" {
			resolved = resolved[:comma]
		}
	}
	actual, err := os.Stat(resolved)
	if err != nil {
		return fmt.Errorf("shortcut icon is unreadable: %w", err)
	}
	expected, err := os.Stat(expectedPath)
	if err != nil {
		return err
	}
	if !os.SameFile(actual, expected) {
		return errors.New("created shortcut points to a different icon")
	}
	return nil
}

func shortcutDigest(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 1<<20 {
		return "", fmt.Errorf("refusing foreign Windows shortcut %s", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, io.LimitReader(file, (1<<20)+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func verifyWindowsShortcut(target, path string) error {
	sum, err := shortcutDigest(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	receipt, err := readReceipt(target)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("refusing foreign Windows shortcut %s", path)
	}
	if err != nil {
		return err
	}
	if !receipt.Desktop || len(receipt.DesktopSHA256) != 64 || sum != receipt.DesktopSHA256 {
		return fmt.Errorf("refusing modified Windows shortcut %s", path)
	}
	return nil
}

func recordWindowsShortcutHash(target string) error {
	spec, err := desktopSpec(target, "windows")
	if err != nil {
		return err
	}
	sum, err := shortcutDigest(spec.path)
	if err != nil {
		return err
	}
	receipt, err := readReceipt(target)
	if err != nil {
		return err
	}
	receipt.DesktopSHA256 = sum
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(target, ".dexo-receipt-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(target, markerName))
}
