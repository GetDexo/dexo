// Package piecehash verifies the ordered SHA-256 pieces of a downloaded file.
package piecehash

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

const MaxHashes = 65536

type SHA256 struct {
	Length int64    `json:"length"`
	Hashes []string `json:"hashes"`
}

func (p *SHA256) Validate(size *int64) error {
	if p == nil {
		return nil
	}
	if p.Length <= 0 || len(p.Hashes) == 0 || len(p.Hashes) > MaxHashes {
		return errors.New("invalid SHA-256 piece length or count")
	}
	for _, hash := range p.Hashes {
		if len(hash) != 64 || hash != strings.ToLower(hash) {
			return errors.New("invalid SHA-256 piece hash")
		}
		if _, err := hex.DecodeString(hash); err != nil {
			return errors.New("invalid SHA-256 piece hash")
		}
	}
	if size != nil {
		if *size <= 0 {
			return errors.New("SHA-256 pieces require a nonempty file")
		}
		count := *size / p.Length
		if *size%p.Length != 0 {
			count++
		}
		if count != int64(len(p.Hashes)) {
			return fmt.Errorf("SHA-256 piece count mismatch: got %d, expected %d", len(p.Hashes), count)
		}
	}
	return nil
}

func (p *SHA256) Verify(file *os.File) error {
	if p == nil {
		return nil
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	if err := p.Validate(&size); err != nil {
		return err
	}
	for i, expected := range p.Hashes {
		if int64(i) > math.MaxInt64/p.Length {
			return errors.New("SHA-256 piece offset overflow")
		}
		start := int64(i) * p.Length
		length := min(p.Length, size-start)
		h := sha256.New()
		if _, err := io.Copy(h, io.NewSectionReader(file, start, length)); err != nil {
			return err
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != expected {
			return fmt.Errorf("SHA-256 piece %d mismatch: expected %s, got %s", i, expected, got)
		}
	}
	return nil
}
