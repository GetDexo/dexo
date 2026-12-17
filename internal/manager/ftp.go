package manager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/GetDexo/dexo/internal/ftp"
	"github.com/GetDexo/dexo/internal/secretref"
)

// AddFTP queues an anonymous, single-stream FTP download.
func (m *Manager) AddFTP(rawURL, output string, category ...string) (Job, error) {
	return m.addFTPAt(rawURL, output, firstCategory(category), nil)
}

func (m *Manager) addFTPAt(rawURL, output, category string, notBefore *time.Time) (Job, error) {
	return m.addFTPWithAuthAt(rawURL, output, category, notBefore, "")
}

func (m *Manager) addFTPWithAuthAt(rawURL, output, category string, notBefore *time.Time, authRef string) (Job, error) {
	u, err := ftp.ValidateURL(rawURL)
	if err != nil {
		return Job{}, err
	}
	if authRef != "" {
		if u.Scheme != "ftps" && u.Scheme != "ftpes" {
			return Job{}, errors.New("FTP credentials require ftps:// or ftpes://")
		}
		if _, err := secretref.Parse(authRef); err != nil {
			return Job{}, errors.New("invalid credential reference")
		}
		secret, err := m.secrets.Get(context.Background(), secretref.Ref(authRef))
		if err != nil {
			return Job{}, errors.New("credential unavailable in native vault")
		}
		clear(secret)
	}
	if output == "" {
		return Job{}, errors.New("output is required")
	}
	absolute, err := filepath.Abs(output)
	if err != nil {
		return Job{}, err
	}
	if info, err := os.Stat(filepath.Dir(absolute)); err != nil || !info.IsDir() {
		return Job{}, errors.New("output directory does not exist")
	}
	if _, err := os.Stat(absolute); err == nil {
		return Job{}, errors.New("output already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Job{}, err
	}
	return m.enqueue(Job{Type: u.Scheme, URL: rawURL, Output: absolute, Category: category, Parts: 1, NotBefore: notBefore, SecretRef: authRef})
}
