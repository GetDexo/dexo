// Command update_smoke exercises the public-release updater against a disposable
// macOS or Linux installation. It is opt-in because it downloads the latest GitHub release.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const oldVersion = "v0.0.0"

func main() {
	if (runtime.GOOS != "darwin" && runtime.GOOS != "linux") || len(os.Args) != 1 {
		fail(errors.New("run from the repository root on macOS or Linux: go run ./scripts/release/update_smoke"))
	}
	if err := smoke(); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, runtime.GOOS+" update smoke:", err)
	os.Exit(1)
}

func smoke() error {
	temp, err := os.MkdirTemp("", "dexo-update-smoke-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	home := filepath.Join(temp, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	env := isolatedEnv(home)
	archiveDir := filepath.Join(temp, "archive")
	if err := os.Mkdir(archiveDir, 0700); err != nil {
		return err
	}
	if _, err := run(nil, "go", "run", "./scripts/release", "-version", oldVersion, "-targets", runtime.GOOS+"/"+runtime.GOARCH, "-out", archiveDir); err != nil {
		return fmt.Errorf("build disposable old release: %w", err)
	}
	base := "dexo-" + oldVersion + "-" + runtime.GOOS + "-" + runtime.GOARCH
	archive := filepath.Join(archiveDir, base+".tar.gz")
	if _, err := run(nil, "tar", "-xzf", archive, "-C", temp); err != nil {
		return fmt.Errorf("extract disposable old release: %w", err)
	}
	installer := filepath.Join(temp, base, "dexo-install")
	target := filepath.Join(temp, "installed")
	installArgs := []string{"install", "-to", target}
	if runtime.GOOS == "linux" {
		installArgs = append(installArgs, "-autostart")
	}
	if _, err := run(env, installer, installArgs...); err != nil {
		return fmt.Errorf("install disposable old release: %w", err)
	}
	cli := filepath.Join(target, "dxo")
	if err := expectVersion(env, cli, oldVersion); err != nil {
		return err
	}

	check, err := run(env, cli, "update", "check", "-json")
	if err != nil {
		return fmt.Errorf("check public update: %w", err)
	}
	var latest struct {
		Version string `json:"latest_version"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal(check, &latest); err != nil || latest.Status != "update_available" || latest.Version == "" {
		return fmt.Errorf("unexpected update check: %s: %v", check, err)
	}
	prepareParent := filepath.Join(temp, "prepare")
	prepared, err := run(env, cli, "update", "prepare", "-dir", prepareParent)
	if err != nil || !strings.Contains(string(prepared), "Verified Dexo "+latest.Version) {
		return fmt.Errorf("prepare public release: %s: %w", prepared, err)
	}
	if err := expectVersion(env, cli, oldVersion); err != nil {
		return fmt.Errorf("prepare changed installed version: %w", err)
	}

	installParent := filepath.Join(temp, "update")
	output, err := run(env, cli, "update", "install", "-dir", installParent, "-to", target)
	if err != nil {
		return fmt.Errorf("launch public update: %s: %w", output, err)
	}
	result := resultPath(string(output))
	if result == "" || !strings.HasPrefix(result, installParent+string(os.PathSeparator)) {
		return fmt.Errorf("updater returned unexpected result path: %s", output)
	}
	if err := awaitInstalled(result); err != nil {
		return err
	}
	if err := expectVersion(env, cli, latest.Version); err != nil {
		return err
	}
	newInstaller := filepath.Join(target, "dexo-install")
	if err := expectStatus(env, newInstaller, target); err != nil {
		return err
	}

	// A verified release can still fail a post-swap step. Make a disposable
	// source copy whose native-host registration helper exits unsuccessfully.
	// The old installed copy must be restored exactly after that failure.
	badSource := filepath.Join(temp, "bad-source")
	if _, err := run(nil, "cp", "-R", target, badSource); err != nil {
		return fmt.Errorf("copy release for rollback injection: %w", err)
	}
	if err := os.WriteFile(filepath.Join(badSource, "dexo-host-install"), []byte("#!/bin/sh\nexit 47\n"), 0700); err != nil {
		return err
	}
	// Use the installer built from this checkout for fault checks. A public
	// release may predate the recovery behavior under test.
	if out, err := run(env, installer, "install", "-from", badSource, "-to", target, "-firefox"); err == nil || !strings.Contains(string(out), "upgrade rolled back") {
		return fmt.Errorf("expected post-swap rollback, got %q (%v)", out, err)
	}
	if err := expectVersion(env, cli, latest.Version); err != nil {
		return fmt.Errorf("version after rollback: %w", err)
	}
	if err := expectStatus(env, newInstaller, target); err != nil {
		return fmt.Errorf("status after rollback: %w", err)
	}

	// Simulate a crash after the old installation was moved aside. The next
	// installer invocation must recover that verified copy and complete.
	backup := target + ".dexo-backup"
	if err := os.Rename(target, backup); err != nil {
		return err
	}
	preparedDir, err := findPreparedRelease(prepareParent, latest.Version)
	if err != nil {
		return err
	}
	if _, err := run(env, installer, "install", "-from", preparedDir, "-to", target); err != nil {
		return fmt.Errorf("recover interrupted update: %w", err)
	}
	if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("recovery backup remains: %v", err)
	}
	if err := expectStatus(env, newInstaller, target); err != nil {
		return fmt.Errorf("status after recovery: %w", err)
	}
	if err := expectVersion(env, cli, latest.Version); err != nil {
		return fmt.Errorf("version after recovery: %w", err)
	}
	if runtime.GOOS == "linux" {
		if _, err := run(env, installer, "uninstall", "-to", target); err != nil {
			return fmt.Errorf("uninstall after recovery: %w", err)
		}
		if err := expectUninstalled(env, installer, target); err != nil {
			return err
		}
	}
	fmt.Printf("verified %s update prepare/install, post-swap rollback, and interrupted-upgrade recovery (%s)\n", runtime.GOOS, latest.Version)
	return nil
}

func isolatedEnv(home string) []string {
	settings := map[string]string{
		"HOME": home, "USERPROFILE": home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"DEXO_HOME":       filepath.Join(home, ".dexo"),
	}
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := settings[name]; !replaced {
			env = append(env, entry)
		}
	}
	for name, value := range settings {
		env = append(env, name+"="+value)
	}
	return env
}

func run(env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.Command(program, args...)
	if env != nil {
		cmd.Env = env
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s %s: %s: %w", program, strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return out, nil
}

func expectVersion(env []string, cli, want string) error {
	out, err := run(env, cli, "version")
	if err != nil || strings.TrimSpace(string(out)) != "dxo "+want {
		return fmt.Errorf("installed version = %q, want %q: %w", strings.TrimSpace(string(out)), "dxo "+want, err)
	}
	return nil
}

func expectStatus(env []string, installer, target string) error {
	out, err := run(env, installer, "status", "-to", target, "-json")
	if err != nil {
		return err
	}
	var status struct {
		Files struct {
			State string `json:"state"`
		} `json:"files"`
		Autostart struct {
			State string `json:"state"`
		} `json:"autostart"`
	}
	if err := json.Unmarshal(out, &status); err != nil || status.Files.State != "ok" {
		return fmt.Errorf("installation integrity status = %s: %v", out, err)
	}
	if runtime.GOOS == "linux" && status.Autostart.State != "ok" {
		return fmt.Errorf("Linux autostart status = %s, want ok", status.Autostart.State)
	}
	return nil
}

func expectUninstalled(env []string, installer, target string) error {
	out, err := run(env, installer, "status", "-to", target, "-json")
	if err != nil {
		return err
	}
	var status struct {
		Files struct {
			State string `json:"state"`
		} `json:"files"`
		Autostart struct {
			State string `json:"state"`
		} `json:"autostart"`
	}
	if err := json.Unmarshal(out, &status); err != nil || status.Files.State != "not_installed" || status.Autostart.State != "absent" {
		return fmt.Errorf("post-uninstall integrity status = %s: %v", out, err)
	}
	return nil
}

func resultPath(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, "Check ") && strings.HasSuffix(line, " for the result.") {
			return strings.TrimSuffix(strings.TrimPrefix(line, "Check "), " for the result.")
		}
	}
	return ""
}

func awaitInstalled(result string) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		data, err := os.ReadFile(result)
		if err == nil {
			if string(data) == "installed\n" {
				return nil
			}
			return fmt.Errorf("update result: %s", strings.TrimSpace(string(data)))
		}
		if !errors.Is(err, os.ErrNotExist) || time.Now().After(deadline) {
			return fmt.Errorf("await update result %s: %w", result, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func findPreparedRelease(parent, version string) (string, error) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return "", err
	}
	base := "dexo-" + version + "-" + runtime.GOOS + "-" + runtime.GOARCH
	for _, entry := range entries {
		candidate := filepath.Join(parent, entry.Name(), base)
		if info, err := os.Stat(filepath.Join(candidate, "dexo-install")); err == nil && info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", errors.New("prepared installer not found")
}
