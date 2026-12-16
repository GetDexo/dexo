// Command smoke extracts the current platform's portable archive, installs it
// into a temporary user-owned directory, checks the CLI, and uninstalls it.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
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
	if err := command(installer, "install", "-to", target); err != nil {
		return err
	}
	cli := filepath.Join(target, "dxo"+programExtension)
	output, err := exec.Command(cli, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("installed CLI version: %s: %w", strings.TrimSpace(string(output)), err)
	}
	if strings.TrimSpace(string(output)) != "dxo "+version {
		return fmt.Errorf("installed CLI version: %q, want %q", strings.TrimSpace(string(output)), "dxo "+version)
	}
	if err := command(installer, "uninstall", "-to", target); err != nil {
		return err
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("installation remains after uninstall: %v", err)
	}
	fmt.Printf("verified install and uninstall for %s/%s\n", runtime.GOOS, runtime.GOARCH)
	return nil
}

func command(program string, args ...string) error {
	output, err := exec.Command(program, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %s: %w", filepath.Base(program), strings.Join(args, " "), strings.TrimSpace(string(output)), err)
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
