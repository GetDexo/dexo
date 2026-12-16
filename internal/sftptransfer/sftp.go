// Package sftptransfer downloads files over SSH using the user's SSH agent.
package sftptransfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

type Config struct {
	URL        string
	Output     string
	ResumePath string
	KnownHosts string // empty uses ~/.ssh/known_hosts
	OnProgress func(done, total int64)
}

type metadata struct {
	URL      string `json:"url"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"`
	Hash     string `json:"sha256,omitempty"`
}

// ValidateURL rejects password-bearing URLs before they can enter job history.
func ValidateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "sftp" || u.Hostname() == "" || u.User == nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("SFTP URL must be sftp://user@host/absolute/file without a query or fragment")
	}
	if _, hasPassword := u.User.Password(); hasPassword {
		return nil, errors.New("SFTP URL must not contain a password; use the OS SSH agent")
	}
	if u.User.Username() == "" || unsafe(u.User.Username()) || u.Path == "" || u.Path == "/" || !strings.HasPrefix(u.Path, "/") || strings.HasSuffix(u.Path, "/") || unsafe(u.Path) {
		return nil, errors.New("SFTP URL needs a username and absolute file path without control characters")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("invalid SFTP port")
		}
	}
	return u, nil
}

func unsafe(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func Download(ctx context.Context, cfg Config) error {
	u, err := ValidateURL(cfg.URL)
	if err != nil {
		return err
	}
	if cfg.Output == "" || cfg.ResumePath == "" {
		return errors.New("output and resume path are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	knownHosts := cfg.KnownHosts
	if knownHosts == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		knownHosts = filepath.Join(home, ".ssh", "known_hosts")
	}
	callback, err := knownhosts.New(knownHosts)
	if err != nil {
		return fmt.Errorf("read known_hosts: %w", err)
	}
	agentConn, err := dialAgent()
	if err != nil {
		return fmt.Errorf("connect SSH agent: %w", err)
	}
	defer agentConn.Close()
	auth := agent.NewClient(agentConn)
	config := &ssh.ClientConfig{User: u.User.Username(), Auth: []ssh.AuthMethod{ssh.PublicKeysCallback(auth.Signers)}, HostKeyCallback: callback, Timeout: 15 * time.Second}
	address := u.Host
	if u.Port() == "" {
		address = net.JoinHostPort(u.Hostname(), "22")
	}
	conn, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("connect SFTP server: %w", err)
	}
	defer conn.Close()
	stop := closeOnCancel(ctx, conn)
	defer close(stop)
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	clientConn, chans, reqs, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("SSH handshake or host key verification: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	sshClient := ssh.NewClient(clientConn, chans, reqs)
	defer sshClient.Close()
	sftpClient, err := sftp.NewClient(sshClient)
	if err != nil {
		return fmt.Errorf("start SFTP subsystem: %w", err)
	}
	defer sftpClient.Close()
	info, err := sftpClient.Lstat(u.Path)
	if err != nil {
		return fmt.Errorf("stat remote SFTP file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errors.New("remote SFTP path is not a regular file")
	}
	want := metadata{URL: cfg.URL, Size: info.Size(), Modified: info.ModTime().Unix()}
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
		cfg.OnProgress(offset, want.Size)
	}
	remote, err := sftpClient.Open(u.Path)
	if err != nil {
		return fmt.Errorf("open remote SFTP file: %w", err)
	}
	defer remote.Close()
	if _, err := remote.Seek(offset, io.SeekStart); err != nil {
		return fmt.Errorf("seek remote SFTP file: %w", err)
	}
	buf := make([]byte, 64<<10)
	done := offset
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		n, readErr := remote.Read(buf)
		if n > 0 {
			written, writeErr := partial.Write(buf[:n])
			done += int64(written)
			if cfg.OnProgress != nil {
				cfg.OnProgress(done, want.Size)
			}
			if writeErr != nil {
				return writeErr
			}
			if written != n {
				return io.ErrShortWrite
			}
			if done > want.Size {
				return errors.New("SFTP file exceeds advertised size")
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
	if done != want.Size {
		return fmt.Errorf("SFTP file size changed: received %d of %d bytes", done, want.Size)
	}
	finalInfo, err := sftpClient.Lstat(u.Path)
	if err != nil || !finalInfo.Mode().IsRegular() || finalInfo.Size() != want.Size || finalInfo.ModTime().Unix() != want.Modified {
		return errors.New("remote SFTP file changed during transfer")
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
		return fmt.Errorf("publish SFTP download: %w", err)
	}
	_ = os.Remove(cfg.ResumePath)
	_ = os.Remove(cfg.ResumePath + ".json")
	published = true
	return nil
}

func openPartial(path string, want metadata) (*os.File, int64, error) {
	info, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, 0, err
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil, 0, errors.New("SFTP partial path is not a regular file")
	}
	metaInfo, metaErr := os.Lstat(path + ".json")
	if metaErr == nil && !metaInfo.Mode().IsRegular() {
		return nil, 0, errors.New("SFTP partial metadata path is not a regular file")
	}
	if metaErr != nil && !errors.Is(metaErr, os.ErrNotExist) {
		return nil, 0, metaErr
	}
	saved := metadata{}
	if data, err := os.ReadFile(path + ".json"); err == nil {
		_ = json.Unmarshal(data, &saved)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, 0, err
	}
	resume := err == nil && want.Modified > 0 && saved.URL == want.URL && saved.Size == want.Size && saved.Modified == want.Modified && saved.Hash != "" && info.Size() <= want.Size
	if resume {
		file, err := os.Open(path)
		if err != nil {
			return nil, 0, err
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
	offset := int64(0)
	if !resume {
		if err := file.Truncate(0); err != nil {
			file.Close()
			return nil, 0, err
		}
	} else {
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

func Cleanup(partial string) {
	_ = os.Remove(partial)
	_ = os.Remove(partial + ".json")
}
