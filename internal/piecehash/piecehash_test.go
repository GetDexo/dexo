package piecehash

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSHA256Verify(t *testing.T) {
	first, last := sha256.Sum256([]byte("abc")), sha256.Sum256([]byte("de"))
	p := &SHA256{Length: 3, Hashes: []string{hex.EncodeToString(first[:]), hex.EncodeToString(last[:])}}
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("abcde"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Verify(f); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("abcXX"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err = os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := p.Verify(f); err == nil || !strings.Contains(err.Error(), "piece 1 mismatch") {
		t.Fatalf("corrupt piece = %v", err)
	}
}

func TestSHA256Validation(t *testing.T) {
	valid := strings.Repeat("a", 64)
	for name, p := range map[string]*SHA256{
		"zero length": {Hashes: []string{valid}},
		"empty":       {Length: 2},
		"uppercase":   {Length: 2, Hashes: []string{strings.ToUpper(valid)}},
		"bad hex":     {Length: 2, Hashes: []string{strings.Repeat("z", 64)}},
		"too many":    {Length: 2, Hashes: make([]string, MaxHashes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := p.Validate(nil); err == nil {
				t.Fatal("accepted invalid pieces")
			}
		})
	}
	if err := (&SHA256{Length: 2, Hashes: []string{valid}}).Validate(new(int64)); err == nil {
		t.Fatal("accepted pieces for empty file")
	}
	size := int64(5)
	if err := (&SHA256{Length: 2, Hashes: []string{valid, valid}}).Validate(&size); err == nil {
		t.Fatal("accepted wrong hash count")
	}
}
