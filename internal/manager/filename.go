package manager

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// SuggestedFileName returns a safe, unique local filename for a user-submitted
// HTTP URL. The random suffix prevents a second job from replacing a file that
// was already downloaded with the same URL path.
func SuggestedFileName(u *url.URL) (string, error) {
	base := filepath.Base(u.Path)
	if base == "." || base == "/" || base == "" {
		base = "download"
	}
	var cleaned strings.Builder
	for _, c := range base {
		if c < 32 || strings.ContainsRune("<>:\"/\\|?*", c) {
			cleaned.WriteByte('_')
		} else {
			cleaned.WriteRune(c)
		}
	}
	base = strings.Trim(cleaned.String(), " .")
	if base == "" {
		base = "download"
	}
	for len(base) > 160 {
		_, size := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-size]
	}
	stem, extension := strings.TrimSuffix(base, filepath.Ext(base)), filepath.Ext(base)
	if stem == "" {
		stem = "download"
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return stem + "-dexo-" + hex.EncodeToString(suffix[:]) + extension, nil
}
