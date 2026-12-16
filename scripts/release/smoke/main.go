// Command smoke extracts the current platform's portable archive, installs it
// into an isolated temporary home, checks status and CLI across an upgrade,
// and uninstalls it.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func main() {
	version := flag.String("version", "", "release version")
	dir := flag.String("dir", "dist", "directory containing the current platform archive")
	flag.Parse()
	if *version == "" || flag.NArg() != 0 {
		fail(errors.New("usage: go run ./scripts/release/smoke -version VERSION -dir ARCHIVE_DIR"))
	}
	if err := smoke(*version, *dir); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "install smoke:", err)
	os.Exit(1)
}

func smoke(version, dir string) error {
	root := fmt.Sprintf("dexo-%s-%s-%s", version, runtime.GOOS, runtime.GOARCH)
	extension := ".tar.gz"
	programExtension := ""
	if runtime.GOOS == "windows" {
		extension, programExtension = ".zip", ".exe"
	}
	archive := filepath.Join(dir, root+extension)
	temp, err := os.MkdirTemp("", "dexo-install-smoke-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if runtime.GOOS == "windows" {
		err = extractZip(archive, temp)
	} else {
		err = extractTarGz(archive, temp)
	}
	if err != nil {
		return err
	}
	installer := filepath.Join(temp, root, "dexo-install"+programExtension)
	target := filepath.Join(temp, "installed")
	home := filepath.Join(temp, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	env := isolatedHomeEnv(home)
	autostart := runtime.GOOS != "windows"
	if err := checkStatus(installer, env, target, "not_installed", "absent", expectedAutostartState(false)); err != nil {
		return fmt.Errorf("before install: %w", err)
	}
	installArgs := []string{"install", "-to", target, "-desktop"}
	if autostart {
		installArgs = append(installArgs, "-autostart")
	}
	if err := command(env, installer, installArgs...); err != nil {
		return err
	}
	if err := checkStatus(installer, env, target, "ok", "ok", expectedAutostartState(autostart)); err != nil {
		return fmt.Errorf("after install: %w", err)
	}
	// A second install is an upgrade and must retain receipt-owned launchers.
	if err := command(env, installer, "install", "-to", target); err != nil {
		return err
	}
	if err := checkStatus(installer, env, target, "ok", "ok", expectedAutostartState(autostart)); err != nil {
		return fmt.Errorf("after upgrade: %w", err)
	}
	cli := filepath.Join(target, "dxo"+programExtension)
	output, err := run(env, cli, "version")
	if err != nil {
		return fmt.Errorf("installed CLI version: %s: %w", strings.TrimSpace(string(output)), err)
	}
	if strings.TrimSpace(string(output)) != "dxo "+version {
		return fmt.Errorf("installed CLI version: %q, want %q", strings.TrimSpace(string(output)), "dxo "+version)
	}
	if err := command(env, installer, "uninstall", "-to", target); err != nil {
		return err
	}
	if err := checkStatus(installer, env, target, "not_installed", "absent", expectedAutostartState(false)); err != nil {
		return fmt.Errorf("after uninstall: %w", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("installation remains after uninstall: %v", err)
	}
	fmt.Printf("verified install, upgrade, status, and uninstall for %s/%s\n", runtime.GOOS, runtime.GOARCH)
	return nil
}

func expectedAutostartState(enabled bool) string {
	if runtime.GOOS == "windows" {
		return "" // Windows HKCU Run entries are outside the temporary HOME.
	}
	if enabled {
		return "ok"
	}
	return "absent"
}

func isolatedHomeEnv(home string) []string {
	set := map[string]string{
		"HOME": home, "USERPROFILE": home,
		"LOCALAPPDATA":    filepath.Join(home, "AppData", "Local"),
		"APPDATA":         filepath.Join(home, "AppData", "Roaming"),
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"DEXO_HOME":       filepath.Join(home, ".dexo"),
	}
	env := make([]string, 0, len(os.Environ())+len(set))
	for _, item := range os.Environ() {
		name, _, ok := strings.Cut(item, "=")
		if _, replaced := set[strings.ToUpper(name)]; !ok || !replaced {
			env = append(env, item)
		}
	}
	for name, value := range set {
		env = append(env, name+"="+value)
	}
	return env
}

func run(env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.Command(program, args...)
	cmd.Env = env
	return cmd.CombinedOutput()
}

func command(env []string, program string, args ...string) error {
	output, err := run(env, program, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %s: %w", filepath.Base(program), strings.Join(args, " "), strings.TrimSpace(string(output)), err)
	}
	return nil
}

type smokeStatus struct {
	Target string `json:"target"`
	Files  struct {
		State string `json:"state"`
	} `json:"files"`
	Desktop struct {
		State string `json:"state"`
	} `json:"desktop"`
	Autostart struct {
		State string `json:"state"`
	} `json:"autostart"`
}

func checkStatus(installer string, env []string, target, files, desktop, autostart string) error {
	output, err := run(env, installer, "status", "-to", target, "-json")
	if err != nil {
		return fmt.Errorf("status -json: %s: %w", strings.TrimSpace(string(output)), err)
	}
	var status smokeStatus
	if err := json.Unmarshal(output, &status); err != nil {
		return fmt.Errorf("invalid status JSON: %w", err)
	}
	if status.Target != target || status.Files.State != files || status.Desktop.State != desktop || (autostart != "" && status.Autostart.State != autostart) {
		return fmt.Errorf("unexpected status: target=%q files=%q desktop=%q autostart=%q; want %q %q %q %q", status.Target, status.Files.State, status.Desktop.State, status.Autostart.State, target, files, desktop, autostart)
	}
	return nil
}

func writeEntry(root, name string, mode os.FileMode, source io.Reader) error {
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("unsafe archive path %q", name)
	}
	path := filepath.Join(root, clean)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, source); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func extractTarGz(archive, target string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer compressed.Close()
	reader := tar.NewReader(compressed)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			return fmt.Errorf("unexpected archive entry %q", header.Name)
		}
		if err := writeEntry(target, header.Name, os.FileMode(header.Mode), reader); err != nil {
			return err
		}
	}
}

func extractZip(archive, target string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("unexpected archive entry %q", entry.Name)
		}
		content, err := entry.Open()
		if err != nil {
			return err
		}
		err = writeEntry(target, entry.Name, entry.Mode(), content)
		content.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
