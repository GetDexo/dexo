//go:build linux || darwin

package torrent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cenkalti/rain/v2/internal/storage"
	"golang.org/x/sys/unix"
)

// openSelectedFile walks from a held root descriptor. O_NOFOLLOW on every
// component prevents a symlink swap between validation and open.
func openSelectedFile(base storage.Storage, name string, size int64) (storage.File, bool, error) {
	if filepath.IsAbs(name) || name == "." || name == ".." || filepath.Clean(name) != name || strings.HasPrefix(name, ".."+string(os.PathSeparator)) {
		return nil, false, fmt.Errorf("unsafe selected file path %q", name)
	}
	fd, err := unix.Open(base.RootDir(), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = unix.Close(fd) }()
	parts := strings.Split(name, string(os.PathSeparator))
	for _, part := range parts[:len(parts)-1] {
		if part == "" || part == "." || part == ".." {
			return nil, false, fmt.Errorf("unsafe selected file path %q", name)
		}
		if err := unix.Mkdirat(fd, part, 0700); err != nil && err != unix.EEXIST {
			return nil, false, err
		}
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, false, err
		}
		var parent unix.Stat_t
		if err := unix.Fstat(next, &parent); err != nil {
			unix.Close(next)
			return nil, false, err
		}
		if parent.Mode&0077 != 0 {
			unix.Close(next)
			return nil, false, fmt.Errorf("selected file parent is not private %q", part)
		}
		unix.Close(fd)
		fd = next
	}
	leaf := parts[len(parts)-1]
	if leaf == "" || leaf == "." || leaf == ".." {
		return nil, false, fmt.Errorf("unsafe selected file path %q", name)
	}
	fileFD, err := unix.Openat(fd, leaf, unix.O_RDWR|unix.O_SYNC|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	exists := err == nil
	if err == unix.ENOENT {
		fileFD, err = unix.Openat(fd, leaf, unix.O_RDWR|unix.O_SYNC|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_CREAT|unix.O_EXCL, 0600)
	}
	if err != nil {
		return nil, false, err
	}
	f := os.NewFile(uintptr(fileFD), leaf)
	var stat unix.Stat_t
	if err := unix.Fstat(fileFD, &stat); err != nil {
		f.Close()
		return nil, false, err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		f.Close()
		return nil, false, fmt.Errorf("selected file is not regular %q", name)
	}
	if stat.Size != size {
		if err := f.Truncate(size); err != nil {
			f.Close()
			return nil, false, err
		}
	}
	return f, exists, nil
}

func validateSelectionScratchDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("scratch path is not a private real directory")
	}
	return nil
}
