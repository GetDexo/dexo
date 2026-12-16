// Command release builds portable Dexo archives for supported desktop platforms.
// It uses only the Go standard library and must be run from the repository root.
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
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type target struct{ os, arch string }

var supported = []target{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}, {"windows", "arm64"}}
var versionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)
var programs = []string{"dxo", "dexo-native-host", "dexo-host-install", "dexo-install", "dexo-desktop"}
var sourceFiles = []string{"LICENSE", "PRIVACY.md", "README.md", "docs/INSTALL.md", "docs/DESKTOP.md", "docs/BROWSER.md", "docs/PLAN.md", "docs/STATUS.md", "docs/BATCH.md", "docs/METALINK.md", "docs/FTP.md", "docs/SFTP.md", "docs/PROXY.md", "docs/TORRENT.md", "docs/TORRENT_SELECTION.md", "docs/CREDENTIALS.md", "docs/SITE_FORMATS.md", "docs/SAFARI.md", "third_party/LICENSE.godbus", "third_party/LICENSE.purego", "third_party/LICENSE.Go-BSD-3", "third_party/LICENSE.wincred", "third_party/LICENSE.pkg-sftp", "third_party/LICENSE.kr-fs", "third_party/LICENSE.x-crypto", "third_party/LICENSE.x-sys", "third_party/LICENSE.rain", "third_party/rain/DEXO_CHANGES.md", "third_party/NOTICES.md", "third_party/LICENSE.GPL-3.0", "third_party/SOURCE.md", "third_party/source/hashicorp-errwrap-v1.1.0.zip", "third_party/source/hashicorp-go-multierror-v1.1.1.zip", "third_party/source/juju-ratelimit-v1.0.2.zip", "third_party/nettools/LICENSE", "third_party/nettools/README.md"}

func main() {
	version := flag.String("version", "", "release version, such as v0.1.0")
	out := flag.String("out", "dist", "output directory")
	targets := flag.String("targets", "", "optional comma-separated GOOS/GOARCH list")
	flag.Parse()
	if err := release(*version, *out, *targets); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func release(version, out, selected string) error {
	if !versionPattern.MatchString(version) {
		return errors.New("version must look like v0.1.0 or v0.1.0-beta.1")
	}
	if _, err := os.Stat("go.mod"); err != nil {
		return errors.New("run from the repository root")
	}
	targets, err := parseTargets(selected)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	existing, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	if len(existing) != 0 {
		return fmt.Errorf("output directory %s must be empty", out)
	}
	var sums []string
	for _, target := range targets {
		name := fmt.Sprintf("dexo-%s-%s-%s", version, target.os, target.arch)
		stage, err := os.MkdirTemp(out, ".dexo-build-*")
		if err != nil {
			return err
		}
		entries, err := buildEntries(stage, target, version)
		if err != nil {
			os.RemoveAll(stage)
			return err
		}
		archiveName := name + ".tar.gz"
		if target.os == "windows" {
			archiveName = name + ".zip"
		}
		archivePath := filepath.Join(out, archiveName)
		if target.os == "windows" {
			err = writeZip(archivePath, name, entries)
		} else {
			err = writeTarGz(archivePath, name, entries)
		}
		os.RemoveAll(stage)
		if err != nil {
			os.Remove(archivePath)
			return err
		}
		data, err := os.ReadFile(archivePath)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		sums = append(sums, fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName))
		fmt.Println(archivePath)
	}
	sort.Strings(sums)
	return os.WriteFile(filepath.Join(out, "SHA256SUMS"), []byte(strings.Join(sums, "")), 0644)
}

func parseTargets(selected string) ([]target, error) {
	if selected == "" {
		return supported, nil
	}
	var result []target
	seen := make(map[string]bool)
	for _, raw := range strings.Split(selected, ",") {
		name := strings.TrimSpace(raw)
		valid := false
		for _, t := range supported {
			if name == t.os+"/"+t.arch {
				result = append(result, t)
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("unsupported target %q", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate target %q", name)
		}
		seen[name] = true
	}
	return result, nil
}

type entry struct {
	path, source string
	mode         fs.FileMode
}

func buildEntries(stage string, target target, version string) ([]entry, error) {
	var entries []entry
	for _, program := range programs {
		filename := program
		if target.os == "windows" {
			filename += ".exe"
		}
		output := filepath.Join(stage, filename)
		args := []string{"build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w"}
		if program == "dxo" {
			args[3] = "-ldflags=-s -w -X main.version=" + version
		}
		args = append(args, "-o", output, "./cmd/"+program)
		cmd := exec.Command("go", args...)
		cmd.Env = append(os.Environ(), "GOOS="+target.os, "GOARCH="+target.arch, "CGO_ENABLED=0")
		if output, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("build %s for %s/%s: %s: %w", program, target.os, target.arch, output, err)
		}
		entries = append(entries, entry{filename, filepath.Join(stage, filename), 0755})
	}
	for _, path := range sourceFiles {
		if _, err := os.Stat(path); err != nil {
			return nil, err
		}
		entries = append(entries, entry{filepath.ToSlash(path), path, 0644})
	}
	for _, root := range []string{"extensions/chromium", "extensions/firefox"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			entries = append(entries, entry{filepath.ToSlash(path), path, 0644})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })
	return entries, nil
}

func writeTarGz(path, root string, entries []entry) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	gz := gzip.NewWriter(f)
	gz.Header.ModTime = time.Unix(0, 0)
	defer func() {
		if e := gz.Close(); err == nil {
			err = e
		}
	}()
	tw := tar.NewWriter(gz)
	defer func() {
		if e := tw.Close(); err == nil {
			err = e
		}
	}()
	for _, entry := range entries {
		data, err := os.ReadFile(entry.source)
		if err != nil {
			return err
		}
		h := &tar.Header{Name: root + "/" + entry.path, Mode: int64(entry.mode.Perm()), Size: int64(len(data)), ModTime: time.Unix(0, 0), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	return nil
}

func writeZip(path, root string, entries []entry) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() {
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	zw := zip.NewWriter(f)
	defer func() {
		if e := zw.Close(); err == nil {
			err = e
		}
	}()
	for _, entry := range entries {
		h := &zip.FileHeader{Name: root + "/" + entry.path, Method: zip.Deflate}
		h.SetMode(entry.mode)
		h.Modified = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		f, err := os.Open(entry.source)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
