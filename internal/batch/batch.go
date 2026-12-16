// Package batch parses bounded lists of HTTP(S) URLs for queue submission.
package batch

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

const (
	DefaultMaxURLs      = 1000
	DefaultMaxBytes     = 1 << 20
	DefaultMaxLineBytes = 4096
)

type Limits struct {
	MaxURLs      int
	MaxBytes     int64
	MaxLineBytes int
}

type LineError struct {
	Line   int
	Reason string
}

func (e *LineError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Reason) }

// Parse returns URLs in input order. Blank lines and full-line comments beginning
// with # are ignored. Duplicates are preserved. It returns no partial result on error.
func Parse(input io.Reader, limits Limits) ([]string, error) {
	if input == nil {
		return nil, errors.New("batch input is required")
	}
	var err error
	limits, err = normalize(limits)
	if err != nil {
		return nil, err
	}
	limited := &io.LimitedReader{R: input, N: limits.MaxBytes + 1}
	reader := bufio.NewReaderSize(limited, 4096)
	urls := make([]string, 0)
	lineNumber := 0
	for {
		var line []byte
		ended := false
		for {
			chunk, readErr := reader.ReadSlice('\n')
			if len(line)+len(chunk) > limits.MaxLineBytes+2 {
				return nil, &LineError{Line: lineNumber + 1, Reason: fmt.Sprintf("exceeds %d bytes", limits.MaxLineBytes)}
			}
			line = append(line, chunk...)
			if errors.Is(readErr, bufio.ErrBufferFull) {
				continue
			}
			if errors.Is(readErr, io.EOF) {
				ended = true
			} else if readErr != nil {
				return nil, fmt.Errorf("read batch input: %w", readErr)
			}
			break
		}
		if len(line) == 0 && ended {
			if limited.N == 0 {
				return nil, fmt.Errorf("batch input exceeds %d bytes", limits.MaxBytes)
			}
			if len(urls) == 0 {
				return nil, errors.New("batch input contains no URLs")
			}
			return urls, nil
		}
		lineNumber++
		line = stringsTrimLineEnd(line)
		if len(line) > limits.MaxLineBytes {
			return nil, &LineError{Line: lineNumber, Reason: fmt.Sprintf("exceeds %d bytes", limits.MaxLineBytes)}
		}
		text := strings.TrimSpace(string(line))
		if lineNumber == 1 {
			text = strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
		}
		if text != "" && !strings.HasPrefix(text, "#") {
			if len(urls) == limits.MaxURLs {
				return nil, &LineError{Line: lineNumber, Reason: fmt.Sprintf("more than %d URLs", limits.MaxURLs)}
			}
			if err := validateURL(text); err != nil {
				return nil, &LineError{Line: lineNumber, Reason: err.Error()}
			}
			urls = append(urls, text)
		}
		if ended {
			if limited.N == 0 {
				return nil, fmt.Errorf("batch input exceeds %d bytes", limits.MaxBytes)
			}
			if len(urls) == 0 {
				return nil, errors.New("batch input contains no URLs")
			}
			return urls, nil
		}
	}
}

func stringsTrimLineEnd(line []byte) []byte {
	if len(line) > 0 && line[len(line)-1] == '\n' {
		line = line[:len(line)-1]
	}
	if len(line) > 0 && line[len(line)-1] == '\r' {
		line = line[:len(line)-1]
	}
	return line
}

func normalize(l Limits) (Limits, error) {
	if l.MaxURLs == 0 {
		l.MaxURLs = DefaultMaxURLs
	}
	if l.MaxBytes == 0 {
		l.MaxBytes = DefaultMaxBytes
	}
	if l.MaxLineBytes == 0 {
		l.MaxLineBytes = DefaultMaxLineBytes
	}
	if l.MaxURLs < 0 || l.MaxBytes < 0 || l.MaxBytes == math.MaxInt64 || l.MaxLineBytes < 0 {
		return l, errors.New("batch limits must be positive")
	}
	return l, nil
}

func validateURL(raw string) error {
	if strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return errors.New("URL contains whitespace")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return errors.New("expected an absolute HTTP or HTTPS URL without embedded credentials")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("URL has an invalid port")
		}
	}
	return nil
}
