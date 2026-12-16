// Command verify checks the contents of Dexo release archives and executes the
// CLI from the archive matching the current platform.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

type target struct{ os, arch string }

var supported = []target{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}, {"windows", "arm64"}}
var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)
var sourceChecksums = map[string]string{
	"third_party/LICENSE.GPL-3.0":                           "3972dc9744f6499f0f9b2dbf76696f2ae7ad8af9b23dde66d6af86c9dfb36986",
	"third_party/source/hashicorp-errwrap-v1.1.0.zip":       "209ae99bc039443e28e4d6bb66517d1756d9468b7578d31f1b63a28103d8e18c",
	"third_party/source/hashicorp-go-multierror-v1.1.1.zip": "972cd841ee51fdeac69c5a301e57f8ea27aebf15fddd7f621d5c240f28c3000c",
	"third_party/source/juju-ratelimit-v1.0.2.zip":          "881dd22b8ec7dadbbb1e9d08ed7eb2c1f1ce8b6b4c48f739bb65f4c7d2ec12ed",
}

func main() {
	version := flag.String("version", "", "release version, such as v0.1.0")
	dir := flag.String("dir", "dist", "release output directory")
	targets := flag.String("targets", "", "optional comma-separated GOOS/GOARCH list")
	flag.Parse()
	if err := verify(*version, *dir, *targets); err != nil {
		fmt.Fprintln(os.Stderr, "verify release:", err)
		os.Exit(1)
	}
}

func verify(version, dir, selected string) error {
	if !versionPattern.MatchString(version) {
		return errors.New("version must look like v0.1.0 or v0.1.0-beta.1")
	}
	targets, err := parseTargets(selected)
	if err != nil {
		return err
	}
	expected := make(map[string]target, len(targets))
	for _, t := range targets {
		name := archiveName(version, t)
		expected[name] = t
	}
	sums, err := readSums(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return err
	}
	if len(sums) != len(expected) {
		return fmt.Errorf("SHA256SUMS lists %d archives; expected %d", len(sums), len(expected))
	}
	for name := range sums {
		if _, ok := expected[name]; !ok {
			return fmt.Errorf("unexpected archive in SHA256SUMS: %s", name)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(files) != len(expected)+1 {
		return fmt.Errorf("release directory has %d entries; expected %d archives and SHA256SUMS", len(files), len(expected))
	}
	for _, file := range files {
		if file.Name() != "SHA256SUMS" {
			if _, ok := expected[file.Name()]; !ok || !file.Type().IsRegular() {
				return fmt.Errorf("unexpected release directory entry: %s", file.Name())
			}
		}
	}
	for name, t := range expected {
		archive := filepath.Join(dir, name)
		if err := checkSum(archive, sums[name]); err != nil {
			return err
		}
		if err := checkArchive(archive, strings.TrimSuffix(strings.TrimSuffix(name, ".tar.gz"), ".zip"), t, version); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Println("verified", name)
	}
	return nil
}

func parseTargets(selected string) ([]target, error) {
	if selected == "" {
		return supported, nil
	}
	var result []target
	seen := make(map[string]bool)
	for _, raw := range strings.Split(selected, ",") {
		name := strings.TrimSpace(raw)
		found := false
		for _, t := range supported {
			if name == t.os+"/"+t.arch {
				result = append(result, t)
				found = true
				break
			}
		}
		if !found || seen[name] {
			return nil, fmt.Errorf("unsupported or duplicate target %q", name)
		}
		seen[name] = true
	}
	return result, nil
}

func archiveName(version string, t target) string {
	suffix := ".tar.gz"
	if t.os == "windows" {
		suffix = ".zip"
	}
	return fmt.Sprintf("dexo-%s-%s-%s%s", version, t.os, t.arch, suffix)
}

func readSums(file string) (map[string]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return nil, errors.New("SHA256SUMS must end with a newline")
	}
	result := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		parts := strings.Split(line, "  ")
		if len(parts) != 2 || len(parts[0]) != 64 || path.Base(parts[1]) != parts[1] {
			return nil, fmt.Errorf("malformed SHA256SUMS line %q", line)
		}
		if _, err := hex.DecodeString(parts[0]); err != nil {
			return nil, fmt.Errorf("malformed checksum for %s: %w", parts[1], err)
		}
		if _, ok := result[parts[1]]; ok {
			return nil, fmt.Errorf("duplicate checksum for %s", parts[1])
		}
		result[parts[1]] = parts[0]
	}
	return result, nil
}

func checkSum(file, expected string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != expected {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", filepath.Base(file), got, expected)
	}
	return nil
}

func checkArchive(file, root string, t target, version string) error {
	contents := make(map[string]bool)
	wantCLI := "dxo"
	if t.os == "windows" {
		wantCLI += ".exe"
	}
	var cli []byte
	visit := func(name string, mode os.FileMode, r io.Reader) error {
		if !strings.HasPrefix(name, root+"/") || path.Clean(name) != name || strings.Contains(name, "\\") {
			return fmt.Errorf("unsafe or unexpected archive path %q", name)
		}
		rel := strings.TrimPrefix(name, root+"/")
		if rel == "" || contents[rel] || mode&os.ModeType != 0 {
			return fmt.Errorf("duplicate or non-regular archive entry %q", name)
		}
		contents[rel] = true
		if rel == wantCLI || rel == programName("dexo-native-host", t) || rel == programName("dexo-host-install", t) || rel == programName("dexo-install", t) || rel == programName("dexo-desktop", t) {
			if t.os != "windows" && mode.Perm()&0111 == 0 {
				return fmt.Errorf("program %s is not executable", rel)
			}
		}
		if rel == wantCLI && t.os == runtime.GOOS && t.arch == runtime.GOARCH {
			// The CLI is normally small; a bound also avoids extracting an untrusted giant file.
			var err error
			cli, err = io.ReadAll(io.LimitReader(r, (100<<20)+1))
			if err != nil {
				return err
			}
			if len(cli) > 100<<20 {
				return errors.New("CLI exceeds 100 MiB")
			}
		} else if expected, ok := sourceChecksums[rel]; ok {
			data, err := io.ReadAll(io.LimitReader(r, (1<<20)+1))
			if err != nil || len(data) > 1<<20 {
				return fmt.Errorf("read bundled source %s: %v", rel, err)
			}
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != expected {
				return fmt.Errorf("bundled source checksum mismatch for %s", rel)
			}
		} else if _, err := io.Copy(io.Discard, r); err != nil {
			return err
		}
		return nil
	}
	if t.os == "windows" {
		zr, err := zip.OpenReader(file)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, f := range zr.File {
			r, err := f.Open()
			if err != nil {
				return err
			}
			err = visit(f.Name, f.Mode(), r)
			closeErr := r.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
		}
	} else {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			if h.Typeflag != tar.TypeReg {
				return fmt.Errorf("non-regular archive entry %q", h.Name)
			}
			if err := visit(h.Name, os.FileMode(h.Mode), tr); err != nil {
				return err
			}
		}
	}
	for _, required := range []string{wantCLI, programName("dexo-native-host", t), programName("dexo-host-install", t), programName("dexo-install", t), programName("dexo-desktop", t), "LICENSE", "PRIVACY.md", "README.md", "docs/INSTALL.md", "docs/DESKTOP.md", "docs/BROWSER.md", "docs/PLAN.md", "docs/STATUS.md", "docs/BATCH.md", "docs/METALINK.md", "docs/FTP.md", "docs/SFTP.md", "docs/PROXY.md", "docs/TORRENT.md", "docs/TORRENT_SELECTION.md", "docs/CREDENTIALS.md", "docs/SITE_FORMATS.md", "docs/SAFARI.md", "third_party/LICENSE.godbus", "third_party/LICENSE.purego", "third_party/LICENSE.Go-BSD-3", "third_party/LICENSE.wincred", "third_party/LICENSE.pkg-sftp", "third_party/LICENSE.kr-fs", "third_party/LICENSE.x-crypto", "third_party/LICENSE.x-sys", "third_party/LICENSE.rain", "third_party/rain/DEXO_CHANGES.md", "third_party/NOTICES.md", "third_party/LICENSE.GPL-3.0", "third_party/SOURCE.md", "third_party/source/hashicorp-errwrap-v1.1.0.zip", "third_party/source/hashicorp-go-multierror-v1.1.1.zip", "third_party/source/juju-ratelimit-v1.0.2.zip", "third_party/nettools/LICENSE", "third_party/nettools/README.md", "extensions/chromium/manifest.json", "extensions/chromium/background.js", "extensions/firefox/manifest.json", "extensions/firefox/background.js"} {
		if !contents[required] {
			return fmt.Errorf("missing required archive entry %s", required)
		}
	}
	if t.os == runtime.GOOS && t.arch == runtime.GOARCH {
		if err := smokeCLI(cli, wantCLI, version); err != nil {
			return err
		}
	}
	return nil
}

func programName(name string, t target) string {
	if t.os == "windows" {
		return name + ".exe"
	}
	return name
}

func smokeCLI(data []byte, name, version string) error {
	if len(data) == 0 {
		return errors.New("native CLI is empty")
	}
	dir, err := os.MkdirTemp("", "dexo-release-smoke-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	program := filepath.Join(dir, name)
	if err := os.WriteFile(program, data, 0700); err != nil {
		return err
	}
	out, err := exec.Command(program, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("native CLI version command failed: %s: %w", out, err)
	}
	if got, want := string(out), "dxo "+version+"\n"; got != want {
		return fmt.Errorf("native CLI version: got %q, want %q", got, want)
	}
	return nil
}
