package metalink

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

const prefix = `<metalink xmlns="urn:ietf:params:xml:ns:metalink">`
const suffix = `</metalink>`
const hash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseFilesAndMirrors(t *testing.T) {
	xml := prefix + `<file name="releases/app.bin"><size>12</size><hash type="sha-1">abc</hash><hash type="sha-256">` + hash + `</hash>` +
		`<url priority="5" location="US">https://mirror.example/app.bin</url><url priority="1">http://origin.example/app.bin</url>` +
		`<url priority="1">http://origin.example/app.bin</url><url>ftp://legacy.example/app.bin</url></file>` +
		`<file name="empty.txt"><size>0</size><url>https://example.com/empty</url></file>` + suffix
	doc, err := Parse(strings.NewReader(xml))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Files) != 2 {
		t.Fatalf("files = %d", len(doc.Files))
	}
	f := doc.Files[0]
	if f.Name != "releases/app.bin" || f.Size == nil || *f.Size != 12 || f.SHA256 != hash {
		t.Fatalf("file = %+v", f)
	}
	if len(f.Mirrors) != 2 || f.Mirrors[0].URL != "http://origin.example/app.bin" || f.Mirrors[0].Priority != 1 || f.Mirrors[1].Location != "US" {
		t.Fatalf("mirrors = %+v", f.Mirrors)
	}
	if doc.Files[1].Size == nil || *doc.Files[1].Size != 0 || doc.Files[1].SHA256 != "" {
		t.Fatalf("empty = %+v", doc.Files[1])
	}
}

func TestParseAllowsSiblingFilesInOneDirectory(t *testing.T) {
	input := prefix + `<file name="release/a.bin"><url>https://example.com/a</url></file>` +
		`<file name="release/b.bin"><url>https://example.com/b</url></file>` + suffix
	doc, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Files) != 2 {
		t.Fatalf("files = %d", len(doc.Files))
	}
}

func TestParseSHA256Pieces(t *testing.T) {
	first, last := sha256.Sum256([]byte("abc")), sha256.Sum256([]byte("de"))
	input := prefix + `<file name="x"><size>5</size><pieces length="3" type="sha-256"><hash>` + hex.EncodeToString(first[:]) + `</hash><hash>` + hex.EncodeToString(last[:]) + `</hash></pieces><url>https://example.com/x</url></file>` + suffix
	doc, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	pieces := doc.Files[0].Pieces
	if pieces == nil || pieces.Length != 3 || len(pieces.Hashes) != 2 || pieces.Hashes[1] != hex.EncodeToString(last[:]) {
		t.Fatalf("pieces = %+v", pieces)
	}
	for name, change := range map[string]string{
		"zero length":  `length="0"`,
		"missing hash": `<hash>` + hex.EncodeToString(first[:]) + `</hash><hash>` + hex.EncodeToString(last[:]) + `</hash>`,
		"typed hash":   `<hash type="sha-256">` + hex.EncodeToString(first[:]) + `</hash>`,
	} {
		t.Run(name, func(t *testing.T) {
			broken := input
			switch name {
			case "zero length":
				broken = strings.Replace(broken, `length="3"`, change, 1)
			case "missing hash":
				broken = strings.Replace(broken, change, "", 1)
			case "typed hash":
				broken = strings.Replace(broken, `<hash>`+hex.EncodeToString(first[:])+`</hash>`, change, 1)
			}
			if _, err := Parse(strings.NewReader(broken)); err == nil {
				t.Fatal("accepted invalid SHA-256 pieces")
			}
		})
	}
}

func TestRejectsUnsafeDocuments(t *testing.T) {
	valid := `<file name="file.bin"><url>https://example.com/file.bin</url></file>`
	cases := map[string]string{
		"wrong namespace":       `<metalink>` + valid + `</metalink>`,
		"no files":              prefix + suffix,
		"doctype":               `<!DOCTYPE metalink [<!ENTITY x "boom">]>` + prefix + valid + suffix,
		"traversal":             prefix + `<file name="a/../evil"><url>https://example.com/file</url></file>` + suffix,
		"windows path":          prefix + `<file name="C:\evil"><url>https://example.com/file</url></file>` + suffix,
		"reserved name":         prefix + `<file name="CON.txt"><url>https://example.com/file</url></file>` + suffix,
		"duplicate names":       prefix + valid + `<file name="FILE.BIN"><url>https://example.com/other</url></file>` + suffix,
		"file before directory": prefix + `<file name="Release"><url>https://example.com/a</url></file><file name="release/app.bin"><url>https://example.com/b</url></file>` + suffix,
		"directory before file": prefix + `<file name="Release/app.bin"><url>https://example.com/a</url></file><file name="release"><url>https://example.com/b</url></file>` + suffix,
		"duplicate sizes":       prefix + `<file name="x"><size>1</size><size>2</size><url>https://example.com/x</url></file>` + suffix,
		"bad size":              prefix + `<file name="x"><size>-1</size><url>https://example.com/x</url></file>` + suffix,
		"bad hash":              prefix + `<file name="x"><hash type="sha-256">ABC</hash><url>https://example.com/x</url></file>` + suffix,
		"duplicate hashes":      prefix + `<file name="x"><hash type="sha-256">` + hash + `</hash><hash type="sha-256">` + hash + `</hash><url>https://example.com/x</url></file>` + suffix,
		"bad priority":          prefix + `<file name="x"><url priority="0">https://example.com/x</url></file>` + suffix,
		"userinfo":              prefix + `<file name="x"><url>https://user@example.com/x</url></file>` + suffix,
		"whitespace URL":        prefix + `<file name="x"><url> https://example.com/x </url></file>` + suffix,
		"relative URL":          prefix + `<file name="x"><url>/x</url></file>` + suffix,
		"unsupported only":      prefix + `<file name="x"><url>ftp://example.com/x</url></file>` + suffix,
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(input)); err == nil {
				t.Fatal("accepted invalid Metalink")
			}
		})
	}
}

func TestLimits(t *testing.T) {
	if _, err := Parse(strings.NewReader(strings.Repeat(" ", int(MaxDocumentBytes)+1))); err == nil {
		t.Fatal("accepted oversized document")
	}
	deep := prefix + strings.Repeat("<x>", maxDepth) + strings.Repeat("</x>", maxDepth) + suffix
	if _, err := Parse(strings.NewReader(deep)); err == nil {
		t.Fatal("accepted excessive nesting")
	}
	mirrors := prefix + `<file name="x">` + strings.Repeat(`<url>https://example.com/x</url>`, maxMirrors+1) + `</file>` + suffix
	if _, err := Parse(strings.NewReader(mirrors)); err == nil {
		t.Fatal("accepted too many mirrors")
	}
}

func TestValidateName(t *testing.T) {
	for _, name := range []string{"app.zip", "folder/app.zip", "多语言/资料.bin"} {
		if err := ValidateName(name); err != nil {
			t.Fatalf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "/tmp/app", "../app", "./app", "dir/../app", "dir//app", "a\\b", "C:foo", "x/COM1.txt", "CON .txt", "x/space ", "x/file?.zip"} {
		if err := ValidateName(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}
