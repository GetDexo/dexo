package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveRejectsPathTraversal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bad.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	entry, err := zw.Create("dexo-v1.2.3-windows-amd64/../outside")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("bad")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := checkArchive(file, "dexo-v1.2.3-windows-amd64", target{"windows", "amd64"}, "v1.2.3"); err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("expected unsafe path rejection, got %v", err)
	}
}

func TestChecksumsRejectTamperingAndDuplicateLines(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "dexo-v1.2.3-linux-amd64.tar.gz")
	if err := os.WriteFile(archive, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("archive"))
	line := hex.EncodeToString(sum[:]) + "  " + filepath.Base(archive) + "\n"
	sumsFile := filepath.Join(dir, "SHA256SUMS")
	if err := os.WriteFile(sumsFile, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	sums, err := readSums(sumsFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkSum(archive, sums[filepath.Base(archive)]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkSum(archive, sums[filepath.Base(archive)]); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
	if err := os.WriteFile(sumsFile, []byte(line+line), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSums(sumsFile); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate line rejection, got %v", err)
	}
}
