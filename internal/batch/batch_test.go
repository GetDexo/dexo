package batch

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestParseOrderCommentsAndDuplicates(t *testing.T) {
	input := "\ufeff  # exported links\r\n\r\n https://example.com/a#fragment \r\nhttp://example.org/file\nhttps://example.com/a#fragment\n"
	got, err := Parse(strings.NewReader(input), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"https://example.com/a#fragment", "http://example.org/file", "https://example.com/a#fragment"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestParseInvalidURLsHaveLineNumbersAndNoPartialResult(t *testing.T) {
	cases := []struct {
		name, raw, reason string
	}{
		{"ftp", "ftp://example.com/file", "HTTP or HTTPS"},
		{"relative", "/file", "HTTP or HTTPS"},
		{"credentials", "https://user:pass@example.com/file", "credentials"},
		{"whitespace", "https://example.com/a b", "whitespace"},
		{"port", "https://example.com:99999/file", "port"},
		{"missing host", "https:///file", "HTTP or HTTPS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader("# comment\nhttps://valid.example/file\n"+tc.raw+"\n"), Limits{})
			if got != nil {
				t.Fatalf("partial result: %q", got)
			}
			var lineErr *LineError
			if !errors.As(err, &lineErr) || lineErr.Line != 3 || !strings.Contains(lineErr.Reason, tc.reason) {
				t.Fatalf("got error %v, want line 3 containing %q", err, tc.reason)
			}
		})
	}
}

func TestParseLimits(t *testing.T) {
	const url = "https://example.com/file"
	for _, tc := range []struct {
		name, input, wantError string
		limits                 Limits
	}{
		{"count", url + "\n" + url + "\n", "line 2: more than 1 URLs", Limits{MaxURLs: 1}},
		{"bytes", url + "\n", "batch input exceeds 24 bytes", Limits{MaxBytes: 24}},
		{"line", url + "\n", "line 1: exceeds 23 bytes", Limits{MaxLineBytes: 23}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(strings.NewReader(tc.input), tc.limits)
			if got != nil || err == nil || err.Error() != tc.wantError {
				t.Fatalf("got URLs %q, error %v; want %q", got, err, tc.wantError)
			}
		})
	}
	got, err := Parse(strings.NewReader(url), Limits{MaxBytes: int64(len(url)), MaxLineBytes: len(url), MaxURLs: 1})
	if err != nil || !reflect.DeepEqual(got, []string{url}) {
		t.Fatalf("exact bounds: URLs %q, error %v", got, err)
	}
}

func TestParseEmptyAndInvalidLimits(t *testing.T) {
	if got, err := Parse(strings.NewReader(" \n # only a comment\n"), Limits{}); got != nil || err == nil || !strings.Contains(err.Error(), "no URLs") {
		t.Fatalf("empty input: URLs %q, error %v", got, err)
	}
	if _, err := Parse(strings.NewReader("https://example.com"), Limits{MaxURLs: -1}); err == nil {
		t.Fatal("negative limit accepted")
	}
	if _, err := Parse(nil, Limits{}); err == nil {
		t.Fatal("nil reader accepted")
	}
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestParseReaderError(t *testing.T) {
	if _, err := Parse(failingReader{}, Limits{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("got %v, want wrapped reader error", err)
	}
}
