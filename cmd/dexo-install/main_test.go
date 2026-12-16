package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, rel := range []string{program("dxo"), program("dexo-native-host"), program("dexo-host-install"), program("dexo-install"), program("dexo-desktop"), "assets/Dexo.ico", "LICENSE", "PRIVACY.md", "README.md", "docs/INSTALL.md", "docs/DESKTOP.md", "docs/BROWSER.md", "docs/PLAN.md", "docs/STATUS.md", "docs/BATCH.md", "docs/METALINK.md", "docs/FTP.md", "docs/SFTP.md", "docs/PROXY.md", "docs/TORRENT.md", "docs/TORRENT_SELECTION.md", "docs/CREDENTIALS.md", "docs/SITE_FORMATS.md", "docs/SAFARI.md", "third_party/LICENSE.godbus", "third_party/LICENSE.purego", "third_party/LICENSE.Go-BSD-3", "third_party/LICENSE.wincred", "third_party/LICENSE.pkg-sftp", "third_party/LICENSE.kr-fs", "third_party/LICENSE.x-crypto", "third_party/LICENSE.x-sys", "third_party/LICENSE.rain", "third_party/rain/DEXO_CHANGES.md", "third_party/NOTICES.md", "third_party/SOURCE.md", "third_party/source/hashicorp-errwrap-v1.1.0.zip", "third_party/source/hashicorp-go-multierror-v1.1.1.zip", "third_party/nettools/LICENSE", "third_party/nettools/README.md", "extensions/chromium/manifest.json", "extensions/chromium/background.js", "extensions/chromium/icons/dexo-128.png", "extensions/firefox/manifest.json", "extensions/firefox/background.js"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("release: "+rel), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestInstallRegistersInstalledHostPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test fixture uses a POSIX helper script")
	}
	source := fixture(t)
	log := filepath.Join(t.TempDir(), "args")
	t.Setenv("DEXO_TEST_ARGS", log)
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$DEXO_TEST_ARGS\"\n"
	if err := os.WriteFile(filepath.Join(source, program("dexo-host-install")), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(source, target, browserOptions{firefox: true}); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := "-host\n" + filepath.Join(target, program("dexo-native-host")) + "\n-firefox\n"
	if string(args) != want {
		t.Fatalf("host registration args: got %q, want %q", args, want)
	}
}

func TestInstallUpgradeAndUninstall(t *testing.T) {
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := verifyInstalled(target); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatalf("repeat install: %v", err)
	}
	if _, err := os.Lstat(upgradeBackupPath(target)); !os.IsNotExist(err) {
		t.Fatalf("backup remains after successful upgrade: %v", err)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target should be gone, got %v", err)
	}
}

func TestUpgradeRollsBackWhenPostInstallFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test fixture uses a POSIX failing helper script")
	}
	oldSource := fixture(t)
	newSource := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(oldSource, target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	oldReadme, err := os.ReadFile(filepath.Join(target, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newSource, "README.md"), []byte("new version"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newSource, program("dexo-host-install")), []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(newSource, target, browserOptions{firefox: true}); err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("expected rollback, got %v", err)
	}
	if err := verifyInstalled(target); err != nil {
		t.Fatalf("old install invalid after rollback: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(target, "README.md"))
	if err != nil || string(got) != string(oldReadme) {
		t.Fatalf("old README changed: %q, %v", got, err)
	}
}

func TestInterruptedUpgradeRestoresOldInstallBeforeRetry(t *testing.T) {
	oldSource := fixture(t)
	newSource := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(oldSource, target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newSource, "README.md"), []byte("new version"), 0600); err != nil {
		t.Fatal(err)
	}
	backup := upgradeBackupPath(target)
	if err := os.Rename(target, backup); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(newSource, target, browserOptions{}); err != nil {
		t.Fatalf("retry after interrupted swap: %v", err)
	}
	if err := verifyInstalled(target); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "README.md")); err != nil || string(data) != "new version" {
		t.Fatalf("retry did not install new version: %q, %v", data, err)
	}
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup remains after retry: %v", err)
	}
}

func TestInterruptedUpgradeWithPromotedTargetRollsBack(t *testing.T) {
	oldSource := fixture(t)
	newSource := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(oldSource, target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	oldReadme, err := os.ReadFile(filepath.Join(target, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	backup := upgradeBackupPath(target)
	if err := os.Rename(target, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newSource, "README.md"), []byte("new version"), 0600); err != nil {
		t.Fatal(err)
	}
	newTarget := filepath.Join(t.TempDir(), "new-app")
	if err := installFrom(newSource, newTarget, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(newTarget, target); err != nil {
		t.Fatal(err)
	}
	if err := recoverPendingUpgrade(target); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "README.md")); err != nil || string(data) != string(oldReadme) {
		t.Fatalf("old install not restored: %q, %v", data, err)
	}
	if err := verifyInstalled(target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup remains after recovery: %v", err)
	}
}

func TestRecoveryRefusesForeignPromotedTarget(t *testing.T) {
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	backup := upgradeBackupPath(target)
	if err := os.Rename(target, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(target, "foreign.txt")
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := recoverPendingUpgrade(target); err == nil {
		t.Fatal("recovery replaced a foreign target")
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "keep" {
		t.Fatalf("foreign target changed: %q, %v", data, err)
	}
	if err := verifyInstalled(backup); err != nil {
		t.Fatalf("backup changed: %v", err)
	}
}

func TestRefusesForeignAndModifiedInstallation(t *testing.T) {
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(target, "my-file")
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(source, target, browserOptions{}); err == nil {
		t.Fatal("overwrote foreign directory")
	}
	if err := uninstallFrom(target, browserOptions{}); err == nil {
		t.Fatal("removed foreign directory")
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "keep" {
		t.Fatalf("foreign data changed: %q, %v", data, err)
	}
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "README.md"), []byte("user modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := uninstallFrom(target, browserOptions{}); err == nil || !strings.Contains(err.Error(), "modified") {
		t.Fatalf("should refuse modified file, got %v", err)
	}
	if err := installFrom(source, target, browserOptions{}); err == nil {
		t.Fatal("upgrade should refuse modified file")
	}
}

func TestRefusesSymlinkReleaseFile(t *testing.T) {
	source := fixture(t)
	path := filepath.Join(source, "README.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(source, "LICENSE"), path); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := installFrom(source, filepath.Join(t.TempDir(), "app"), browserOptions{}); err == nil {
		t.Fatal("accepted symlink release file")
	}
}
