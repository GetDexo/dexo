// dexo-install copies an extracted portable release to a per-user directory.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

const markerName = ".dexo-install.json"

type receipt struct {
	Format        int               `json:"format"`
	Files         map[string]string `json:"files"`
	Desktop       bool              `json:"desktop,omitempty"`
	DesktopSHA256 string            `json:"desktop_sha256,omitempty"`
	Autostart     bool              `json:"autostart,omitempty"`
}

type browserOptions struct {
	chromeID  string
	edgeID    string
	firefox   bool
	chrome    bool
	edge      bool
	desktop   bool
	autostart bool
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "apply-update" {
		failIf(runApplyUpdate(os.Args[2:]))
		return
	}
	if len(os.Args) < 2 || (os.Args[1] != "install" && os.Args[1] != "uninstall" && os.Args[1] != "status") {
		fail(errors.New("usage: dexo-install install [-from DIR] [-to DIR] [-desktop] [-autostart] [-chrome-id ID] [-edge-id ID] [-firefox] | dexo-install uninstall [-to DIR] [-desktop] [-autostart] [-chrome] [-edge] [-firefox] | dexo-install status [-to DIR] [-json]"))
	}
	action := os.Args[1]
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	from := flags.String("from", "", "extracted release directory (defaults to installer location)")
	to := flags.String("to", "", "per-user installation directory")
	chromeID := flags.String("chrome-id", "", "installed Chrome extension ID")
	edgeID := flags.String("edge-id", "", "installed Edge extension ID")
	chrome := flags.Bool("chrome", false, "unregister Chrome on uninstall")
	edge := flags.Bool("edge", false, "unregister Edge on uninstall")
	firefox := flags.Bool("firefox", false, "register or unregister Firefox native host")
	desktop := flags.Bool("desktop", false, "install or remove a per-user desktop launcher")
	autostart := flags.Bool("autostart", false, "start the per-user service at login")
	jsonOutput := flags.Bool("json", false, "print installation status as JSON")
	if err := flags.Parse(os.Args[2:]); err != nil {
		fail(err)
	}
	if flags.NArg() != 0 {
		fail(errors.New("unexpected positional arguments"))
	}
	target := *to
	if target == "" {
		var err error
		target, err = defaultTarget(runtime.GOOS)
		if err != nil {
			fail(err)
		}
	}
	options := browserOptions{chromeID: *chromeID, edgeID: *edgeID, firefox: *firefox, chrome: *chrome, edge: *edge, desktop: *desktop, autostart: *autostart}
	if action == "status" {
		if *from != "" || *chromeID != "" || *edgeID != "" || *chrome || *edge || *firefox || *desktop || *autostart {
			fail(errors.New("status accepts only -to and -json"))
		}
		result, err := collectStatus(target)
		failIf(err)
		failIf(printStatus(os.Stdout, result, *jsonOutput))
		return
	}
	if *jsonOutput {
		fail(errors.New("-json is only available with status"))
	}
	if action == "install" {
		if *chrome || *edge {
			fail(errors.New("use -chrome and -edge only with uninstall"))
		}
		source := *from
		if source == "" {
			self, err := os.Executable()
			if err != nil {
				fail(err)
			}
			source = filepath.Dir(self)
		}
		failIf(installFrom(source, target, options))
		fmt.Println("Installed Dexo in", target)
	} else {
		if *from != "" || *chromeID != "" || *edgeID != "" {
			fail(errors.New("-from, -chrome-id, and -edge-id are installation options"))
		}
		failIf(uninstallFrom(target, options))
		fmt.Println("Removed Dexo from", target)
	}
}

// apply-update runs from the verified release outside the installation.
// The parent CLI holds Windows executables open; wait until it exits before
// replacing the installation directory.
func runApplyUpdate(args []string) error {
	f := flag.NewFlagSet("apply-update", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	from := f.String("from", "", "verified extracted release")
	to := f.String("to", "", "installed directory")
	waitPID := f.String("wait-pid", "", "parent CLI process")
	result := f.String("result", "", "update result file")
	if err := f.Parse(args); err != nil || f.NArg() != 0 || *from == "" || *to == "" || *result == "" {
		return errors.New("invalid internal update handoff")
	}
	pid, err := strconv.Atoi(*waitPID)
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return errors.New("invalid update parent process")
	}
	if _, err := os.Stat(filepath.Join(*from, program("dexo-install"))); err != nil {
		return fmt.Errorf("prepared release missing installer: %w", err)
	}
	wait, err := parentWaiter(pid)
	if err != nil {
		return err
	}
	fmt.Println("READY")
	if err := wait(); err != nil {
		return recordUpdateResult(*result, err)
	}
	err = installFrom(*from, *to, browserOptions{})
	return recordUpdateResult(*result, err)
}

func recordUpdateResult(path string, updateErr error) error {
	message := "installed\n"
	if updateErr != nil {
		message = "failed: " + updateErr.Error() + "\n"
	}
	if err := os.WriteFile(path, []byte(message), 0600); err != nil {
		return fmt.Errorf("record update result: %w", err)
	}
	return updateErr
}

func failIf(err error) {
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "dexo-install:", err)
	os.Exit(1)
}

func defaultTarget(goos string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch goos {
	case "darwin":
		return filepath.Join(home, "Applications", "Dexo"), nil
	case "linux":
		return filepath.Join(home, ".local", "share", "dexo"), nil
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, "Dexo", "app"), nil
	default:
		return "", errors.New("unsupported operating system")
	}
}

func program(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func installFrom(source, target string, browsers browserOptions) error {
	if err := validateBrowserIDs(browsers); err != nil {
		return err
	}
	var err error
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return err
	}
	if source == target || strings.HasPrefix(target+string(os.PathSeparator), source+string(os.PathSeparator)) {
		return errors.New("destination must be outside the extracted release directory")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	if err := rejectSymlink(target); err != nil {
		return err
	}
	if err := recoverPendingUpgrade(target); err != nil {
		return err
	}
	oldExists := false
	var oldReceipt receipt
	if _, err := os.Lstat(target); err == nil {
		oldExists = true
		if err := verifyInstalled(target); err != nil {
			return fmt.Errorf("refusing to replace existing directory: %w", err)
		}
		oldReceipt, err = readReceipt(target)
		if err != nil {
			return err
		}
		browsers.desktop = browsers.desktop || oldReceipt.Desktop
		browsers.autostart = browsers.autostart || oldReceipt.Autostart
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if browsers.desktop {
		if err := verifyDesktopLauncher(target, runtime.GOOS); err != nil {
			return err
		}
	}
	if browsers.autostart {
		if err := verifyAutostart(target, runtime.GOOS); err != nil {
			return err
		}
	}
	stage, err := os.MkdirTemp(filepath.Dir(target), ".dexo-stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	files, err := releaseFiles(source)
	if err != nil {
		return err
	}
	receipt := receipt{Format: 1, Files: make(map[string]string, len(files)), Desktop: browsers.desktop, DesktopSHA256: oldReceipt.DesktopSHA256, Autostart: browsers.autostart}
	for _, rel := range files {
		from := filepath.Join(source, filepath.FromSlash(rel))
		to := filepath.Join(stage, filepath.FromSlash(rel))
		sum, err := copyRegular(from, to)
		if err != nil {
			return err
		}
		receipt.Files[rel] = sum
	}
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, markerName), append(data, '\n'), 0600); err != nil {
		return err
	}
	backup := ""
	if oldExists {
		backup = upgradeBackupPath(target)
		if err := renameInstallPath(target, backup); err != nil {
			return err
		}
	}
	if err := renameInstallPath(stage, target); err != nil {
		if backup != "" {
			if restoreErr := renameInstallPath(backup, target); restoreErr != nil {
				return fmt.Errorf("promote staged update: %w; old files remain at %s; restore failed: %v", err, backup, restoreErr)
			}
		}
		return err
	}
	postErr := finishInstall(target, browsers, oldExists)
	if postErr != nil {
		if backup != "" {
			if err := restoreOldInstall(target, backup); err != nil {
				return fmt.Errorf("upgrade failed: %w; rollback: %v", postErr, err)
			}
			return fmt.Errorf("upgrade rolled back: %w", postErr)
		}
		return postErr
	}
	if backup != "" {
		if err := discardOldBackup(backup); err != nil {
			return fmt.Errorf("installed but could not remove old copy: %w", err)
		}
	}
	// Keep the previous shortcut and its receipt hash intact until every
	// rollback-capable upgrade step has completed. Otherwise a later failure
	// could restore the old receipt beside a newly hashed shortcut.
	if oldExists && browsers.desktop && runtime.GOOS == "windows" {
		if err := installDesktopLauncher(target, runtime.GOOS); err != nil {
			return fmt.Errorf("installed but Windows desktop launcher update failed: %w", err)
		}
		if err := recordWindowsShortcutHash(target); err != nil {
			return fmt.Errorf("installed but Windows shortcut receipt update failed: %w", err)
		}
	}
	return nil
}

// A fixed, target-specific backup makes the old installation recoverable if
// the process exits between renaming the old directory and promoting the new
// one. When both directories exist, a previous install may have stopped
// before completing its post-install actions, so restore the verified old
// installation and let the requested install run again from the beginning.
func upgradeBackupPath(target string) string {
	return target + ".dexo-backup"
}

func recoverPendingUpgrade(target string) error {
	backup := upgradeBackupPath(target)
	if _, err := os.Lstat(backup); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := rejectSymlink(backup); err != nil {
		return fmt.Errorf("cannot recover previous upgrade: %w", err)
	}
	if err := verifyInstalled(backup); err != nil {
		return fmt.Errorf("cannot recover previous upgrade; backup at %s is not a verified Dexo installation: %w", backup, err)
	}
	if _, err := os.Lstat(target); err == nil {
		if err := verifyInstalled(target); err != nil {
			return fmt.Errorf("cannot recover previous upgrade; refusing to replace target %s: %w", target, err)
		}
		return restoreOldInstall(target, backup)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := renameInstallPath(backup, target); err != nil {
		return fmt.Errorf("restore previous installation from %s: %w", backup, err)
	}
	return nil
}

// Move the promoted directory aside before restoring the old one. Deleting
// it first could remove only some files (notably on Windows if one is open),
// leaving an unverifiable target that blocks recovery on the next attempt.
func restoreOldInstall(target, backup string) error {
	discard, err := os.MkdirTemp(filepath.Dir(target), ".dexo-incomplete-*")
	if err != nil {
		return err
	}
	if err := os.Remove(discard); err != nil {
		return err
	}
	if err := renameInstallPath(target, discard); err != nil {
		return err
	}
	if err := renameInstallPath(backup, target); err != nil {
		if restoreErr := renameInstallPath(discard, target); restoreErr != nil {
			return fmt.Errorf("old copy remains at %s; new copy remains at %s; restore new target failed: %v; original error: %w", backup, discard, restoreErr, err)
		}
		return err
	}
	if err := os.RemoveAll(discard); err != nil {
		return fmt.Errorf("old installation restored, but incomplete new copy remains at %s: %w", discard, err)
	}
	return nil
}

// Move the old copy away from the recovery path before deleting it. If file
// removal fails halfway through, a partial backup must not block the next
// upgrade or be mistaken for a complete rollback source.
func discardOldBackup(backup string) error {
	discard, err := os.MkdirTemp(filepath.Dir(backup), ".dexo-obsolete-*")
	if err != nil {
		return err
	}
	if err := os.Remove(discard); err != nil {
		return err
	}
	if err := renameInstallPath(backup, discard); err != nil {
		return err
	}
	if err := os.RemoveAll(discard); err != nil {
		return fmt.Errorf("old copy remains at %s: %w", discard, err)
	}
	return nil
}

func finishInstall(target string, browsers browserOptions, upgrading bool) error {
	if browsers.desktop && !(upgrading && runtime.GOOS == "windows") {
		if err := installDesktopLauncher(target, runtime.GOOS); err != nil {
			return fmt.Errorf("files installed, desktop launcher failed: %w", err)
		}
		if runtime.GOOS == "windows" {
			if err := recordWindowsShortcutHash(target); err != nil {
				return fmt.Errorf("files installed, shortcut receipt failed: %w", err)
			}
		}
	}
	if browsers.autostart {
		if err := installAutostart(target, runtime.GOOS); err != nil {
			return fmt.Errorf("files installed, service autostart failed: %w", err)
		}
	}
	if browsers.chromeID != "" || browsers.edgeID != "" || browsers.firefox {
		args := []string{"-host", filepath.Join(target, program("dexo-native-host"))}
		if browsers.chromeID != "" {
			args = append(args, "-chrome-id", browsers.chromeID)
		}
		if browsers.edgeID != "" {
			args = append(args, "-edge-id", browsers.edgeID)
		}
		if browsers.firefox {
			args = append(args, "-firefox")
		}
		if out, err := exec.Command(filepath.Join(target, program("dexo-host-install")), args...).CombinedOutput(); err != nil {
			return fmt.Errorf("files installed, browser registration failed: %s: %w", out, err)
		}
	}
	return nil
}

func validateBrowserIDs(b browserOptions) error {
	for _, id := range []string{b.chromeID, b.edgeID} {
		if id == "" {
			continue
		}
		if len(id) != 32 {
			return errors.New("Chrome and Edge extension IDs must be 32 characters")
		}
		for _, c := range id {
			if c < 'a' || c > 'p' {
				return errors.New("invalid Chrome or Edge extension ID")
			}
		}
	}
	return nil
}

func releaseFiles(source string) ([]string, error) {
	files := []string{program("dxo"), program("dexo-native-host"), program("dexo-host-install"), program("dexo-install"), program("dexo-desktop"), "assets/Dexo.ico", "LICENSE", "PRIVACY.md", "README.md", "docs/INSTALL.md", "docs/DESKTOP.md", "docs/BROWSER.md", "docs/PLAN.md", "docs/STATUS.md", "docs/BATCH.md", "docs/METALINK.md", "docs/FTP.md", "docs/SFTP.md", "docs/PROXY.md", "docs/TORRENT.md", "docs/TORRENT_SELECTION.md", "docs/CREDENTIALS.md", "docs/SITE_FORMATS.md", "docs/SAFARI.md", "third_party/LICENSE.godbus", "third_party/LICENSE.purego", "third_party/LICENSE.Go-BSD-3", "third_party/LICENSE.wincred", "third_party/LICENSE.pkg-sftp", "third_party/LICENSE.kr-fs", "third_party/LICENSE.x-crypto", "third_party/LICENSE.x-sys", "third_party/LICENSE.rain", "third_party/rain/DEXO_CHANGES.md", "third_party/NOTICES.md", "third_party/SOURCE.md", "third_party/source/hashicorp-errwrap-v1.1.0.zip", "third_party/source/hashicorp-go-multierror-v1.1.1.zip", "third_party/nettools/LICENSE", "third_party/nettools/README.md", "extensions/chromium/manifest.json", "extensions/chromium/background.js", "extensions/firefox/manifest.json", "extensions/firefox/background.js"}
	known := make(map[string]bool, len(files))
	for _, file := range files {
		known[file] = true
	}
	for _, dir := range []string{"extensions/chromium", "extensions/firefox"} {
		err := filepath.WalkDir(filepath.Join(source, filepath.FromSlash(dir)), func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("release file %s is not regular", name)
			}
			rel, err := filepath.Rel(source, name)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if !known[rel] {
				files = append(files, rel)
				known[rel] = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

func copyRegular(source, target string) (string, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("release file %s is not regular", source)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return "", err
	}
	from, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer from.Close()
	to, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(to, hash), from)
	closeErr := to.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func rejectSymlink(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlink installation path %s", path)
	}
	return nil
}

func verifyInstalled(target string) error {
	if err := rejectSymlink(target); err != nil {
		return err
	}
	receipt, err := readReceipt(target)
	if err != nil {
		return err
	}
	if receipt.Format != 1 || len(receipt.Files) == 0 {
		return errors.New("unrecognized installation receipt")
	}
	seen := make(map[string]bool)
	err = filepath.WalkDir(target, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(target, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == markerName {
			return nil
		}
		want, ok := receipt.Files[rel]
		if !ok || !entry.Type().IsRegular() {
			return fmt.Errorf("unknown or non-regular file %s", rel)
		}
		if rel == "" || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
			return fmt.Errorf("invalid receipt path %s", rel)
		}
		blob, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(blob)
		if hex.EncodeToString(sum[:]) != want {
			return fmt.Errorf("modified installation file %s", rel)
		}
		seen[rel] = true
		return nil
	})
	if err != nil {
		return err
	}
	if len(seen) != len(receipt.Files) {
		return errors.New("installation is missing files")
	}
	return nil
}

func readReceipt(target string) (receipt, error) {
	data, err := os.ReadFile(filepath.Join(target, markerName))
	if err != nil {
		return receipt{}, err
	}
	var result receipt
	if err := json.Unmarshal(data, &result); err != nil {
		return receipt{}, err
	}
	return result, nil
}

func uninstallFrom(target string, browsers browserOptions) error {
	var err error
	target, err = filepath.Abs(target)
	if err != nil {
		return err
	}
	if err := verifyInstalled(target); err != nil {
		return fmt.Errorf("refusing to remove directory: %w", err)
	}
	installedReceipt, err := readReceipt(target)
	if err != nil {
		return err
	}
	browsers.desktop = browsers.desktop || installedReceipt.Desktop
	browsers.autostart = browsers.autostart || installedReceipt.Autostart
	if browsers.desktop {
		if err := verifyDesktopLauncher(target, runtime.GOOS); err != nil {
			return err
		}
	}
	if browsers.autostart {
		if err := verifyAutostart(target, runtime.GOOS); err != nil {
			return err
		}
	}
	selected := []string{}
	for _, item := range []struct {
		name    string
		enabled bool
	}{{"chrome", browsers.chrome}, {"edge", browsers.edge}, {"firefox", browsers.firefox}} {
		if !item.enabled {
			continue
		}
		owned, err := hostPointsTo(target, item.name)
		if err != nil {
			return err
		}
		if owned {
			selected = append(selected, "-"+item.name)
		}
	}
	if len(selected) > 0 {
		args := append([]string{"-uninstall"}, selected...)
		if out, err := exec.Command(filepath.Join(target, program("dexo-host-install")), args...).CombinedOutput(); err != nil {
			return fmt.Errorf("browser unregistration failed: %s: %w", out, err)
		}
	}
	if browsers.desktop {
		if err := removeDesktopLauncher(target, runtime.GOOS); err != nil {
			return err
		}
	}
	if browsers.autostart {
		if err := removeAutostart(target, runtime.GOOS); err != nil {
			return err
		}
	}
	return os.RemoveAll(target)
}

func hostPointsTo(target, browser string) (bool, error) {
	manifest, err := hostManifestPath(browser)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(manifest)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var value struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return false, fmt.Errorf("refusing to replace unreadable browser registration %s", manifest)
	}
	if value.Name != "net.getdexo.bridge" || !samePath(value.Path, filepath.Join(target, program("dexo-native-host"))) {
		return false, fmt.Errorf("browser registration %s points to another installation", manifest)
	}
	return true, nil
}

func hostManifestPath(browser string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	var rel string
	switch runtime.GOOS {
	case "darwin":
		rel = map[string]string{"chrome": "Library/Application Support/Google/Chrome/NativeMessagingHosts", "edge": "Library/Application Support/Microsoft Edge/NativeMessagingHosts", "firefox": "Library/Application Support/Mozilla/NativeMessagingHosts"}[browser]
	case "linux":
		rel = map[string]string{"chrome": ".config/google-chrome/NativeMessagingHosts", "edge": ".config/microsoft-edge/NativeMessagingHosts", "firefox": ".mozilla/native-messaging-hosts"}[browser]
	case "windows":
		rel = "AppData/Local/Dexo/NativeMessagingHosts/" + browser
	default:
		return "", errors.New("unsupported operating system")
	}
	return filepath.Join(home, filepath.FromSlash(rel), "net.getdexo.bridge.json"), nil
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}
