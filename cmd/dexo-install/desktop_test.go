package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Validate the installed Linux launcher with the desktop entry parser and
// confirm that its icon points at a file copied by the installer.
func TestNativeDesktopEntrySmoke(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux desktop entry only")
	}
	if _, err := exec.LookPath("desktop-file-validate"); err != nil {
		t.Skipf("desktop-file-validate unavailable: %v", err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	target := filepath.Join(home, "installed", "Dexo")
	if err := installFrom(fixture(t), target, browserOptions{desktop: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := desktopSpec(target, "linux")
	if err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("desktop-file-validate", spec.path).CombinedOutput(); err != nil {
		t.Fatalf("desktop-file-validate rejected Dexo launcher: %s: %v", output, err)
	}
	icon := filepath.Join(target, "extensions", "chromium", "icons", "dexo-128.png")
	if _, err := os.Stat(icon); err != nil {
		t.Fatalf("installed launcher icon missing: %v", err)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopLauncherFormatsAndOwnership(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(home, "Dexo's $ Apps", "app")
	for _, goos := range []string{"darwin", "linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", "")
			spec, err := launcherFor(target, home, goos)
			if err != nil {
				t.Fatal(err)
			}
			if goos == "darwin" {
				if spec.path != filepath.Join(home, "Applications", "Dexo.app") {
					t.Fatalf("app path = %s", spec.path)
				}
				wrapper := string(spec.files["Contents/MacOS/Dexo"])
				if !strings.Contains(wrapper, `Dexo'\''s $ Apps`) || !strings.Contains(wrapper, `"$@"`) {
					t.Fatalf("unsafe app wrapper: %s", wrapper)
				}
				if !strings.Contains(string(spec.files["Contents/Info.plist"]), "<key>CFBundleIconFile</key><string>Dexo.icns</string>") || len(spec.files["Contents/Resources/Dexo.icns"]) == 0 {
					t.Fatal("macOS launcher is missing its bundled Dexo icon")
				}
			} else if goos == "linux" {
				if spec.path != filepath.Join(home, ".local", "share", "applications", "dexo.desktop") {
					t.Fatalf("desktop path = %s", spec.path)
				}
				content := string(spec.files[""])
				expectedIcon := strings.ReplaceAll(filepath.Join(target, "extensions", "chromium", "icons", "dexo-128.png"), `\`, `\\`)
				if !strings.Contains(content, `Exec="`) || !strings.Contains(content, `\$ Apps`) || !strings.Contains(content, "Terminal=false") || !strings.Contains(content, "Icon="+expectedIcon) {
					t.Fatalf("desktop entry = %s", content)
				}
			} else {
				if !strings.HasSuffix(spec.path, filepath.Join("Microsoft", "Windows", "Start Menu", "Programs", "Dexo.lnk")) {
					t.Fatalf("Start Menu path = %s", spec.path)
				}
				if len(spec.files) != 0 {
					t.Fatal("Windows shortcut must be created by Shell Link COM")
				}
			}
		})
	}
}

func TestDesktopInstallUpgradeAndUninstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_DATA_HOME", "")
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(source, target, browserOptions{desktop: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := desktopSpec(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyDesktopLauncher(target, runtime.GOOS); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(spec.path); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		icon := filepath.Join(spec.path, "Contents", "Resources", "Dexo.icns")
		if data, err := os.ReadFile(icon); err != nil || string(data) != string(desktopAppIcon) {
			t.Fatalf("installed macOS launcher icon mismatch: %v", err)
		}
	}
	if runtime.GOOS == "linux" {
		icon := filepath.Join(target, "extensions", "chromium", "icons", "dexo-128.png")
		if _, err := os.Stat(icon); err != nil {
			t.Fatalf("desktop entry icon is missing: %v", err)
		}
		if !strings.Contains(string(spec.files[""]), "Icon="+icon+"\n") {
			t.Fatalf("desktop entry does not point at installed icon: %s", spec.files[""])
		}
	}
	// The receipt keeps the launcher registered even when upgrade omits -desktop.
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	receipt, err := readReceipt(target)
	if err != nil || !receipt.Desktop {
		t.Fatalf("desktop receipt = %+v, %v", receipt, err)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(spec.path); !os.IsNotExist(err) {
		t.Fatalf("launcher remained after uninstall: %v", err)
	}
}

func TestDesktopRefusesForeignAndModifiedLauncher(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_DATA_HOME", "")
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	spec, err := desktopSpec(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(spec.path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spec.path, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(source, target, browserOptions{desktop: true}); err == nil {
		t.Fatal("overwrote foreign launcher")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("installation was created after launcher refusal: %v", err)
	}
	if err := os.Remove(spec.path); err != nil {
		t.Fatal(err)
	}
	if err := installFrom(source, target, browserOptions{desktop: true}); err != nil {
		t.Fatal(err)
	}
	modified := spec.path
	if runtime.GOOS == "darwin" {
		modified = filepath.Join(spec.path, "Contents", "Info.plist")
	}
	if err := os.WriteFile(modified, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := uninstallFrom(target, browserOptions{}); err == nil || !strings.Contains(err.Error(), "modified") {
		t.Fatalf("removed modified launcher: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("installation lost after refusal: %v", err)
	}
}

func TestMacDesktopRefusesModifiedIcon(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS app icon only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(fixture(t), target, browserOptions{desktop: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := desktopSpec(target, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	icon := filepath.Join(spec.path, "Contents", "Resources", "Dexo.icns")
	if err := os.WriteFile(icon, []byte("foreign icon"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := uninstallFrom(target, browserOptions{}); err == nil || !strings.Contains(err.Error(), "modified desktop launcher file") {
		t.Fatalf("removed app with modified icon: %v", err)
	}
	if err := installFrom(fixture(t), target, browserOptions{}); err == nil || !strings.Contains(err.Error(), "modified desktop launcher file") {
		t.Fatalf("replaced app with modified icon: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("installation lost after refusal: %v", err)
	}
}

func TestMacDesktopUpgradesKnownIconlessLauncher(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS app launcher only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	if err := installFrom(source, target, browserOptions{desktop: true}); err != nil {
		t.Fatal(err)
	}
	spec, err := desktopSpec(target, "darwin")
	if err != nil {
		t.Fatal(err)
	}
	legacy := legacyMacDesktopLauncher(spec)
	if err := os.WriteFile(filepath.Join(spec.path, "Contents", "Info.plist"), legacy.files["Contents/Info.plist"], 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(spec.path, "Contents", "Resources", "Dexo.icns")); err != nil {
		t.Fatal(err)
	}
	if err := verifyDesktopLauncher(target, "darwin"); err != nil {
		t.Fatalf("known old app was rejected: %v", err)
	}
	if err := installFrom(source, target, browserOptions{}); err != nil {
		t.Fatalf("upgrade from iconless app failed: %v", err)
	}
	if err := verifyDesktopLauncherFiles(spec); err != nil {
		t.Fatalf("upgraded app does not contain the current icon: %v", err)
	}
	if err := uninstallFrom(target, browserOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopRejectsSymlinkAndNestedTarget(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("launcher available on macOS and Linux")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	target := filepath.Join(t.TempDir(), "app")
	spec, err := desktopSpec(target, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(spec.path), 0700); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(t.TempDir(), "foreign")
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreign, spec.path); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := verifyDesktopLauncher(target, runtime.GOOS); err == nil {
		t.Fatal("accepted symlink launcher")
	}
	if err := removeDesktopLauncher(target, runtime.GOOS); err == nil {
		t.Fatal("removed symlink launcher")
	}
	if data, err := os.ReadFile(foreign); err != nil || string(data) != "keep" {
		t.Fatalf("foreign target changed: %q, %v", data, err)
	}
	if _, err := desktopSpec(filepath.Dir(spec.path), runtime.GOOS); err == nil {
		t.Fatal("accepted nested installation and launcher")
	}
}
