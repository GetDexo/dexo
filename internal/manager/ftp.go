package manager

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/GetDexo/dexo/internal/ftp"
)

// AddFTP queues an anonymous, single-stream FTP download.
func (m *Manager) AddFTP(rawURL, output string, category ...string) (Job, error) {
	if _, err := ftp.ValidateURL(rawURL); err != nil {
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
	return m.enqueue(Job{Type: "ftp", URL: rawURL, Output: absolute, Category: firstCategory(category), Parts: 1})
}
