// Package ftp downloads passive FTP files. ftps:// uses implicit TLS and
// ftpes:// upgrades with AUTH TLS before login. Both protect control and data.
package ftp

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Config struct {
	URL        string
	Output     string
	ResumePath string
	OnProgress func(done, total int64)
	Username   string
	Password   string
	TLSConfig  *tls.Config // optional trust roots for callers; verification stays enabled
}

type metadata struct {
	URL  string `json:"url"`
	Size int64  `json:"size"`
	MDTM string `json:"mdtm"`
	Hash string `json:"sha256,omitempty"`
}

// ValidateURL accepts credential-free FTP, implicit FTPS, or explicit FTPS URLs.
func ValidateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "ftp" && u.Scheme != "ftps" && u.Scheme != "ftpes") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("FTP URL must be an absolute ftp://, ftps://, or ftpes:// file URL without credentials, query, or fragment")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("invalid FTP port")
		}
	}
	if u.Path == "" || u.Path == "/" || strings.HasSuffix(u.Path, "/") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return nil, errors.New("FTP URL must name a file and must not contain control characters")
	}
	return u, nil
}

func Download(ctx context.Context, cfg Config) error {
	u, err := ValidateURL(cfg.URL)
	if err != nil {
		return err
	}
	if cfg.Output == "" || cfg.ResumePath == "" {
		return errors.New("output and resume path are required")
	}
	if cfg.Username != "" && (u.Scheme == "ftp" || cfg.Password == "" || !validLogin(cfg.Username) || !validLogin(cfg.Password)) {
		return errors.New("FTP credentials require ftps:// or ftpes:// and valid username and password")
	}
	if cfg.Password != "" && cfg.Username == "" {
		return errors.New("FTP username is required for a password")
	}
	if cfg.TLSConfig != nil && cfg.TLSConfig.InsecureSkipVerify {
		return errors.New("FTPS certificate verification cannot be disabled")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	address := u.Host
	if u.Port() == "" {
		port := "21"
		if u.Scheme == "ftps" {
			port = "990"
		}
		address = net.JoinHostPort(u.Hostname(), port)
	}
	control, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("connect FTP server: %w", err)
	}
	defer control.Close()
	stopControl := closeOnCancel(ctx, control)
	defer close(stopControl)
	var tlsConfig *tls.Config
	if u.Scheme == "ftps" || u.Scheme == "ftpes" {
		tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()}
		if cfg.TLSConfig != nil {
			tlsConfig = cfg.TLSConfig.Clone()
			tlsConfig.ServerName = u.Hostname()
			if tlsConfig.MinVersion < tls.VersionTLS12 {
				tlsConfig.MinVersion = tls.VersionTLS12
			}
		}
	}
	c := &session{conn: control, reader: bufio.NewReader(control)}
	if u.Scheme == "ftps" {
		secure := tls.Client(control, tlsConfig)
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("FTPS control TLS handshake: %w", err)
		}
		control = secure
		c = &session{conn: control, reader: bufio.NewReader(control)}
	}
	if code, _, err := c.response(); err != nil || code != 220 {
		return protocolError("greeting", code, err)
	}
	if u.Scheme == "ftpes" {
		if code, _, err := c.command("AUTH TLS"); err != nil || code != 234 {
			return protocolError("AUTH TLS upgrade", code, err)
		}
		if c.reader.Buffered() != 0 {
			return errors.New("unexpected plaintext after AUTH TLS")
		}
		secure := tls.Client(control, tlsConfig)
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("FTPS control TLS handshake: %w", err)
		}
		control = secure
		c = &session{conn: control, reader: bufio.NewReader(control)}
	}
	username, password := "anonymous", "anonymous@"
	if cfg.Username != "" {
		username, password = cfg.Username, cfg.Password
	}
	if code, _, err := c.command("USER " + username); err != nil {
		return errors.New("FTP login failed")
	} else if code == 331 {
		if code, _, err := c.command("PASS " + password); err != nil || code != 230 {
			return errors.New("FTP login failed")
		}
	} else if code != 230 {
		return errors.New("FTP login failed")
	}
	if tlsConfig != nil {
		if code, _, err := c.command("PBSZ 0"); err != nil || code != 200 {
			return protocolError("private data setup", code, err)
		}
		if code, _, err := c.command("PROT P"); err != nil || code != 200 {
			return protocolError("private data setup", code, err)
		}
	}
	if code, _, err := c.command("TYPE I"); err != nil || code != 200 {
		return protocolError("binary mode", code, err)
	}
	filePath := u.Path
	code, sizeText, err := c.command("SIZE " + filePath)
	if err != nil {
		return err
	}
	size := int64(-1)
	if code == 213 {
		size, err = strconv.ParseInt(strings.TrimSpace(sizeText), 10, 64)
		if err != nil || size < 0 {
			return errors.New("FTP server returned invalid SIZE")
		}
	}
	code, mdtm, err := c.command("MDTM " + filePath)
	if err != nil {
		return err
	}
	if code != 213 {
		mdtm = ""
	}
	want := metadata{URL: cfg.URL, Size: size, MDTM: strings.TrimSpace(mdtm)}
	partial, offset, err := openPartial(cfg.ResumePath, want)
	if err != nil {
		return err
	}
	defer partial.Close()
	published := false
	defer func() {
		if !published {
			_ = savePartial(partial, cfg.ResumePath+".json", want)
		}
	}()
	if cfg.OnProgress != nil {
		cfg.OnProgress(offset, max(size, 0))
	}
	port, err := c.passivePort()
	if err != nil {
		return err
	}
	if offset > 0 {
		if code, _, err := c.command(fmt.Sprintf("REST %d", offset)); err != nil {
			return err
		} else if code != 350 {
			// A server without REST can still be used by restarting the transfer.
			if err := partial.Truncate(0); err != nil {
				return err
			}
			if _, err := partial.Seek(0, io.SeekStart); err != nil {
				return err
			}
			offset = 0
			if cfg.OnProgress != nil {
				cfg.OnProgress(0, max(size, 0))
			}
		}
	}
	peer := control.RemoteAddr().(*net.TCPAddr).IP.String()
	data, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(peer, strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("connect FTP passive data port: %w", err)
	}
	stopData := closeOnCancel(ctx, data)
	defer close(stopData)
	defer data.Close()
	if code, _, err := c.command("RETR " + filePath); err != nil || (code != 125 && code != 150) {
		return protocolError("retrieve file", code, err)
	}
	if tlsConfig != nil {
		secure := tls.Client(data, tlsConfig.Clone())
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("FTPS data TLS handshake: %w", err)
		}
		data = secure
	}
	buf := make([]byte, 64<<10)
	done := offset
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_ = data.SetReadDeadline(time.Now().Add(30 * time.Second))
		n, readErr := data.Read(buf)
		if n > 0 {
			written, writeErr := partial.Write(buf[:n])
			done += int64(written)
			if cfg.OnProgress != nil {
				cfg.OnProgress(done, max(size, 0))
			}
			if writeErr != nil {
				return writeErr
			}
			if written != n {
				return io.ErrShortWrite
			}
			if size >= 0 && done > size {
				return errors.New("FTP file exceeds advertised size")
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return readErr
		}
	}
	_ = data.Close()
	if code, _, err := c.response(); err != nil || code != 226 {
		return protocolError("transfer completion", code, err)
	}
	if size >= 0 && done != size {
		return fmt.Errorf("FTP file size changed: received %d of %d bytes", done, size)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := partial.Sync(); err != nil {
		return err
	}
	if err := partial.Close(); err != nil {
		return err
	}
	if err := os.Link(cfg.ResumePath, cfg.Output); err != nil {
		return fmt.Errorf("publish FTP download: %w", err)
	}
	_ = os.Remove(cfg.ResumePath)
	_ = os.Remove(cfg.ResumePath + ".json")
	published = true
	return nil
}

func validLogin(value string) bool {
	if len(value) > 2048 || value == "" {
		return false
	}
	return utf8.ValidString(value) && strings.IndexFunc(value, unicode.IsControl) < 0
}

func openPartial(path string, want metadata) (*os.File, int64, error) {
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, 0, err
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, 0, errors.New("FTP partial path is not a regular file")
	}
	saved := metadata{}
	meta, metaErr := os.ReadFile(path + ".json")
	if metaInfo, err := os.Lstat(path + ".json"); err == nil && !metaInfo.Mode().IsRegular() {
		return nil, 0, errors.New("FTP partial metadata path is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, 0, err
	}
	if metaErr == nil {
		_ = json.Unmarshal(meta, &saved)
	} else if !errors.Is(metaErr, os.ErrNotExist) {
		return nil, 0, metaErr
	}
	resume := err == nil && want.Size >= 0 && want.MDTM != "" && saved.URL == want.URL && saved.Size == want.Size && saved.MDTM == want.MDTM && saved.Hash != "" && info.Size() <= want.Size
	if resume {
		file, openErr := os.Open(path)
		if openErr != nil {
			return nil, 0, openErr
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, file)
		closeErr := file.Close()
		if copyErr != nil {
			return nil, 0, copyErr
		}
		if closeErr != nil {
			return nil, 0, closeErr
		}
		resume = hex.EncodeToString(hash.Sum(nil)) == saved.Hash
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, 0, err
	}
	if !resume {
		if err := file.Truncate(0); err != nil {
			file.Close()
			return nil, 0, err
		}
	}
	offset := int64(0)
	if resume {
		offset = info.Size()
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		file.Close()
		return nil, 0, err
	}
	data, _ := json.Marshal(want)
	if err := os.WriteFile(path+".json", data, 0600); err != nil {
		file.Close()
		return nil, 0, err
	}
	return file, offset, nil
}

func savePartial(file *os.File, path string, meta metadata) error {
	if err := file.Sync(); err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	meta.Hash = hex.EncodeToString(hash.Sum(nil))
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

type session struct {
	conn   net.Conn
	reader *bufio.Reader
}

func (c *session) command(line string) (int, string, error) {
	if strings.ContainsAny(line, "\r\n\x00") {
		return 0, "", errors.New("invalid FTP command")
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if _, err := io.WriteString(c.conn, line+"\r\n"); err != nil {
		return 0, "", err
	}
	return c.response()
}

func (c *session) response() (int, string, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	line, err := c.reader.ReadString('\n')
	if err != nil {
		return 0, "", err
	}
	if len(line) < 4 || line[0] < '0' || line[0] > '9' || line[1] < '0' || line[1] > '9' || line[2] < '0' || line[2] > '9' || (line[3] != ' ' && line[3] != '-') {
		return 0, "", errors.New("invalid FTP response")
	}
	code, _ := strconv.Atoi(line[:3])
	message := strings.TrimSpace(line[4:])
	if line[3] == '-' {
		for i := 0; i < 100; i++ {
			line, err = c.reader.ReadString('\n')
			if err != nil {
				return 0, "", err
			}
			if strings.HasPrefix(line, fmt.Sprintf("%03d ", code)) {
				return code, strings.TrimSpace(line[4:]), nil
			}
		}
		return 0, "", errors.New("FTP multiline response too long")
	}
	return code, message, nil
}

func (c *session) passivePort() (int, error) {
	code, text, err := c.command("EPSV")
	if err != nil {
		return 0, err
	}
	if code == 229 {
		open := strings.IndexByte(text, '(')
		close := strings.LastIndexByte(text, ')')
		if open < 0 || close <= open+4 {
			return 0, errors.New("invalid EPSV response")
		}
		parts := text[open+1 : close]
		sep := parts[0]
		fields := strings.Split(parts, string(sep))
		if len(fields) != 5 || fields[0] != "" || fields[1] != "" || fields[2] != "" || fields[4] != "" {
			return 0, errors.New("invalid EPSV response")
		}
		return parsePort(fields[3])
	}
	if _, ok := c.conn.RemoteAddr().(*net.TCPAddr); !ok {
		return 0, errors.New("invalid FTP control peer")
	}
	if c.conn.RemoteAddr().(*net.TCPAddr).IP.To4() == nil {
		return 0, errors.New("FTP server does not support EPSV over IPv6")
	}
	code, text, err = c.command("PASV")
	if err != nil || code != 227 {
		return 0, protocolError("passive mode", code, err)
	}
	open := strings.IndexByte(text, '(')
	close := strings.LastIndexByte(text, ')')
	if open < 0 || close <= open {
		return 0, errors.New("invalid PASV response")
	}
	fields := strings.Split(text[open+1:close], ",")
	if len(fields) != 6 {
		return 0, errors.New("invalid PASV response")
	}
	a, err1 := strconv.Atoi(strings.TrimSpace(fields[4]))
	b, err2 := strconv.Atoi(strings.TrimSpace(fields[5]))
	if err1 != nil || err2 != nil || a < 0 || a > 255 || b < 0 || b > 255 {
		return 0, errors.New("invalid PASV port")
	}
	return parsePort(strconv.Itoa(a*256 + b))
}

func parsePort(raw string) (int, error) {
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("invalid FTP passive port")
	}
	return port, nil
}

func protocolError(action string, code int, err error) error {
	if err != nil {
		return fmt.Errorf("FTP %s: %w", action, err)
	}
	return fmt.Errorf("FTP %s: server replied %d", action, code)
}

func closeOnCancel(ctx context.Context, conn net.Conn) chan struct{} {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	return done
}

// Cleanup removes only this job's partial and metadata files.
func Cleanup(partial string) {
	_ = os.Remove(partial)
	_ = os.Remove(partial + ".json")
}
