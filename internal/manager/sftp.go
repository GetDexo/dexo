package manager

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/GetDexo/dexo/internal/sftptransfer"
)

// AddSFTP queues an agent-authenticated SFTP file without persisting secrets.
func (m *Manager) AddSFTP(rawURL, output string, category ...string) (Job, error) {
	return m.addSFTPAt(rawURL, output, firstCategory(category), nil)
}

func (m *Manager) addSFTPAt(rawURL, output, category string, notBefore *time.Time) (Job, error) {
	if _, err := sftptransfer.ValidateURL(rawURL); err != nil {
		return Job{}, err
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
	return m.enqueue(Job{Type: "sftp", URL: rawURL, Output: absolute, Category: category, Parts: 1, NotBefore: notBefore})
}
