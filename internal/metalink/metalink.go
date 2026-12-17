// Package metalink parses the HTTP(S) subset of Metalink v4 (RFC 5854).
// Parsing does not download data or establish that a publisher is trusted.
package metalink

import (
	"bytes"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/GetDexo/dexo/internal/piecehash"
)

const (
	Namespace              = "urn:ietf:params:xml:ns:metalink"
	MaxDocumentBytes int64 = 4 << 20
	maxDepth               = 64
	maxFiles               = 1000
	maxMirrors             = 64
)

type Document struct{ Files []File }

// File describes one output. Name is a safe, relative slash-separated path.
// Size is nil when the Metalink does not specify a size. SHA256 is the
// lowercase hex hash of the complete file, or empty when absent.
type File struct {
	Name    string            `json:"name"`
	Size    *int64            `json:"size,omitempty"`
	SHA256  string            `json:"sha256,omitempty"`
	Pieces  *piecehash.SHA256 `json:"pieces,omitempty"`
	Mirrors []Mirror          `json:"mirrors"`
}

type Mirror struct {
	URL      string `json:"url"`
	Priority int    `json:"priority"`
	Location string `json:"location,omitempty"`
}

type xmlDocument struct {
	XMLName xml.Name  `xml:"urn:ietf:params:xml:ns:metalink metalink"`
	Files   []xmlFile `xml:"urn:ietf:params:xml:ns:metalink file"`
}
type xmlFile struct {
	Name   string      `xml:"name,attr"`
	Sizes  []string    `xml:"urn:ietf:params:xml:ns:metalink size"`
	Hashes []xmlHash   `xml:"urn:ietf:params:xml:ns:metalink hash"`
	Pieces []xmlPieces `xml:"urn:ietf:params:xml:ns:metalink pieces"`
	URLs   []xmlURL    `xml:"urn:ietf:params:xml:ns:metalink url"`
}
type xmlPieces struct {
	Type   string    `xml:"type,attr"`
	Length string    `xml:"length,attr"`
	Hashes []xmlHash `xml:"urn:ietf:params:xml:ns:metalink hash"`
}
type xmlHash struct {
	Type  string `xml:"type,attr"`
	Value string `xml:",chardata"`
}
type xmlURL struct {
	Priority string `xml:"priority,attr"`
	Location string `xml:"location,attr"`
	Value    string `xml:",chardata"`
}

// Parse reads one bounded Metalink v4 XML document. It accepts only files with
// at least one usable absolute HTTP(S) mirror. Unsupported schemes are ignored.
func Parse(r io.Reader) (Document, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxDocumentBytes+1))
	if err != nil {
		return Document{}, err
	}
	if int64(len(data)) > MaxDocumentBytes {
		return Document{}, fmt.Errorf("metalink exceeds %d bytes", MaxDocumentBytes)
	}
	if err := checkXML(data); err != nil {
		return Document{}, err
	}
	var raw xmlDocument
	if err := xml.Unmarshal(data, &raw); err != nil {
		return Document{}, fmt.Errorf("decode metalink: %w", err)
	}
	if raw.XMLName.Space != Namespace || raw.XMLName.Local != "metalink" {
		return Document{}, errors.New("not a Metalink v4 document")
	}
	if len(raw.Files) == 0 || len(raw.Files) > maxFiles {
		return Document{}, errors.New("metalink must contain 1 to 1000 files")
	}
	result := Document{Files: make([]File, 0, len(raw.Files))}
	seenNames := make(map[string]bool)
	seenDirectories := make(map[string]bool)
	for _, input := range raw.Files {
		file, err := parseFile(input)
		if err != nil {
			return Document{}, fmt.Errorf("file %q: %w", input.Name, err)
		}
		key := strings.ToLower(file.Name)
		if seenNames[key] {
			return Document{}, fmt.Errorf("duplicate file name %q", file.Name)
		}
		if seenDirectories[key] {
			return Document{}, fmt.Errorf("file name %q conflicts with a directory", file.Name)
		}
		parts := strings.Split(key, "/")
		for i := 1; i < len(parts); i++ {
			directory := strings.Join(parts[:i], "/")
			if seenNames[directory] {
				return Document{}, fmt.Errorf("file name %q conflicts with file %q", file.Name, directory)
			}
		}
		for i := 1; i < len(parts); i++ {
			seenDirectories[strings.Join(parts[:i], "/")] = true
		}
		seenNames[key] = true
		result.Files = append(result.Files, file)
	}
	return result, nil
}

func checkXML(data []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("invalid XML: %w", err)
		}
		switch token.(type) {
		case xml.Directive:
			return errors.New("XML directives are not allowed")
		case xml.StartElement:
			depth++
			if depth > maxDepth {
				return errors.New("XML nesting too deep")
			}
		case xml.EndElement:
			depth--
		}
	}
}

func parseFile(raw xmlFile) (File, error) {
	if err := ValidateName(raw.Name); err != nil {
		return File{}, err
	}
	file := File{Name: raw.Name}
	if len(raw.Sizes) > 1 {
		return File{}, errors.New("multiple size elements")
	}
	if len(raw.Sizes) == 1 {
		value := raw.Sizes[0]
		if value == "" || strings.TrimSpace(value) != value {
			return File{}, errors.New("invalid size")
		}
		size, err := strconv.ParseInt(value, 10, 64)
		if err != nil || size < 0 {
			return File{}, errors.New("invalid size")
		}
		file.Size = &size
	}
	for _, h := range raw.Hashes {
		if h.Type != "sha-256" {
			continue
		}
		if file.SHA256 != "" {
			return File{}, errors.New("multiple SHA-256 hashes")
		}
		if len(h.Value) != 64 || h.Value != strings.ToLower(h.Value) {
			return File{}, errors.New("invalid SHA-256 hash")
		}
		if _, err := hex.DecodeString(h.Value); err != nil {
			return File{}, errors.New("invalid SHA-256 hash")
		}
		file.SHA256 = h.Value
	}
	for _, group := range raw.Pieces {
		if group.Type != "sha-256" {
			continue
		}
		if file.Pieces != nil {
			return File{}, errors.New("multiple SHA-256 piece groups")
		}
		if group.Length == "" || strings.TrimSpace(group.Length) != group.Length {
			return File{}, errors.New("invalid SHA-256 piece length")
		}
		length, err := strconv.ParseInt(group.Length, 10, 64)
		if err != nil || length <= 0 {
			return File{}, errors.New("invalid SHA-256 piece length")
		}
		pieces := &piecehash.SHA256{Length: length, Hashes: make([]string, 0, len(group.Hashes))}
		for _, h := range group.Hashes {
			if h.Type != "" {
				return File{}, errors.New("SHA-256 piece hash must not have a type attribute")
			}
			pieces.Hashes = append(pieces.Hashes, h.Value)
		}
		if err := pieces.Validate(file.Size); err != nil {
			return File{}, err
		}
		file.Pieces = pieces
	}
	if len(raw.URLs) > maxMirrors {
		return File{}, errors.New("too many mirrors")
	}
	seen := make(map[string]bool)
	for _, u := range raw.URLs {
		mirror, include, err := parseMirror(u)
		if err != nil {
			return File{}, err
		}
		if include && !seen[mirror.URL] {
			file.Mirrors = append(file.Mirrors, mirror)
			seen[mirror.URL] = true
		}
	}
	if len(file.Mirrors) == 0 {
		return File{}, errors.New("no usable HTTP(S) mirror")
	}
	sort.SliceStable(file.Mirrors, func(i, j int) bool { return file.Mirrors[i].Priority < file.Mirrors[j].Priority })
	return file, nil
}

func parseMirror(raw xmlURL) (Mirror, bool, error) {
	if raw.Value != strings.TrimSpace(raw.Value) {
		return Mirror{}, false, errors.New("mirror URL has surrounding whitespace")
	}
	u, err := url.Parse(raw.Value)
	if err != nil {
		return Mirror{}, false, errors.New("invalid mirror URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Mirror{}, false, nil
	}
	if u.Host == "" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || strings.ContainsAny(u.Host, " \t\r\n") {
		return Mirror{}, false, errors.New("invalid HTTP(S) mirror URL")
	}
	priority := 999999
	if raw.Priority != "" {
		priority, err = strconv.Atoi(raw.Priority)
		if err != nil || priority < 1 || priority > 999999 {
			return Mirror{}, false, errors.New("invalid mirror priority")
		}
	}
	if raw.Location != "" {
		if len(raw.Location) != 2 {
			return Mirror{}, false, errors.New("invalid mirror location")
		}
		for _, c := range raw.Location {
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') {
				return Mirror{}, false, errors.New("invalid mirror location")
			}
		}
	}
	return Mirror{URL: u.String(), Priority: priority, Location: raw.Location}, true, nil
}

// ValidateName rejects paths that could escape an output root or fail on common
// desktop filesystems. It is intentionally stricter than RFC 5854's minimum.
func ValidateName(name string) error {
	if name == "" || len(name) > 1024 || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../") || strings.Contains(name, "\\") || path.Clean(name) != name {
		return errors.New("unsafe file name")
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." || len(part) > 255 || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return errors.New("unsafe file name")
		}
		for _, c := range part {
			if c < 32 || c == 127 || strings.ContainsRune("<>:\"|?*", c) {
				return errors.New("unsafe file name")
			}
		}
		base := strings.TrimRight(strings.ToUpper(strings.SplitN(part, ".", 2)[0]), " .")
		if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || (len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9') {
			return errors.New("reserved file name")
		}
	}
	return nil
}
