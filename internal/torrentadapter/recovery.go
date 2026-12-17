package torrentadapter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// RecoverLegacyCopy copies an explicitly identified, unmarked legacy output
// into a new private root. The old tree is never changed. Run verifies the
// copied pieces against the torrent's hashes before starting downloads.
func RecoverLegacyCopy(ctx context.Context, stateDir, id, sourceRoot, destinationParent string) (string, func(), error) {
	if id == "" || id == "." || id == ".." || filepath.Base(id) != id {
		return "", nil, errors.New("invalid torrent job ID")
	}
	db, err := os.Lstat(databasePath(stateDir, id))
	if err != nil || !db.Mode().IsRegular() {
		return "", nil, errors.New("legacy torrent resume database is missing or invalid")
	}
	if _, err := os.Lstat(ownerStatePath(stateDir, id)); !os.IsNotExist(err) {
		return "", nil, errors.New("torrent already has an ownership marker or marker cannot be inspected")
	}
	source, err := filepath.Abs(sourceRoot)
	if err != nil {
		return "", nil, err
	}
	st, err := os.Lstat(source)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", nil, errors.New("legacy output must be an existing real directory")
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return "", nil, err
	}
	if _, err := os.Lstat(ownerOutputPath(source, id)); !os.IsNotExist(err) {
		return "", nil, errors.New("legacy output already has an ownership marker or marker cannot be inspected")
	}
	parent, err := filepath.Abs(destinationParent)
	if err != nil {
		return "", nil, err
	}
	pst, err := os.Lstat(parent)
	if err != nil || !pst.IsDir() || pst.Mode()&os.ModeSymlink != 0 {
		return "", nil, errors.New("recovery destination must be an existing real directory")
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", nil, err
	}
	if parent == filepath.Dir(source) || parent == source || strings.HasPrefix(parent, source+string(os.PathSeparator)) {
		return "", nil, errors.New("recovery destination must be outside the legacy output directory")
	}
	dest := filepath.Join(parent, id)
	if err := os.Mkdir(dest, 0700); err != nil {
		return "", nil, fmt.Errorf("create empty recovery destination: %w", err)
	}
	created := &recoveryCreated{}
	if err := created.record(dest); err != nil {
		return "", nil, err
	}
	ok := false
	defer func() {
		if !ok {
			created.remove()
		}
	}()
	if err := copyLegacyTree(ctx, source, dest, created); err != nil {
		return "", nil, err
	}
	current, err := os.Lstat(source)
	if err != nil || !os.SameFile(st, current) {
		return "", nil, errors.New("legacy output was replaced during recovery")
	}
	if err := createOwnership(stateDir, dest, id); err != nil {
		return "", nil, err
	}
	if err := created.record(ownerOutputPath(dest, id)); err != nil {
		_ = clearOwnership(stateDir, dest, id)
		return "", nil, err
	}
	f, err := os.OpenFile(recoveryPath(stateDir, id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		_ = clearOwnership(stateDir, dest, id)
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(recoveryPath(stateDir, id))
		_ = clearOwnership(stateDir, dest, id)
		return "", nil, err
	}
	ok = true
	rollback := func() {
		owned, _, _ := ownership(stateDir, dest, id)
		if owned {
			_ = os.Remove(ownerStatePath(stateDir, id))
			_ = os.Remove(recoveryPath(stateDir, id))
			created.remove()
		}
	}
	return parent, rollback, nil
}

func copyLegacyTree(ctx context.Context, source, dest string, created *recoveryCreated) error {
	before, err := os.Lstat(source)
	if err != nil || !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return errors.New("legacy directory changed during recovery")
	}
	entries, err := os.ReadDir(source)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		from, to := filepath.Join(source, entry.Name()), filepath.Join(dest, entry.Name())
		st, err := os.Lstat(from)
		if err != nil {
			return err
		}
		switch {
		case st.Mode().IsRegular():
			in, err := os.Open(from)
			if err != nil {
				return err
			}
			opened, err := in.Stat()
			if err != nil || !os.SameFile(st, opened) {
				in.Close()
				return errors.New("legacy file changed while opening it")
			}
			out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				in.Close()
				return err
			}
			if err := created.record(to); err != nil {
				out.Close()
				in.Close()
				return err
			}
			_, copyErr := io.Copy(out, &contextReader{ctx: ctx, reader: in})
			last, statErr := in.Stat()
			copied, copiedStatErr := out.Stat()
			closeErr := out.Close()
			in.Close()
			// The initial record describes an empty file. Capture its completed
			// size and timestamp before cleanup considers removing it.
			if copiedStatErr == nil {
				created.entries = append(created.entries, recoveryEntry{to, copied})
			}
			if copiedStatErr != nil {
				return copiedStatErr
			}
			if statErr != nil || !os.SameFile(st, last) || last.Size() != st.Size() || !last.ModTime().Equal(st.ModTime()) {
				return errors.New("legacy file changed during recovery")
			}
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case st.IsDir() && st.Mode()&os.ModeSymlink == 0:
			if err := os.Mkdir(to, 0700); err != nil {
				return err
			}
			if err := created.record(to); err != nil {
				return err
			}
			if err := copyLegacyTree(ctx, from, to, created); err != nil {
				return err
			}
		default:
			return fmt.Errorf("legacy output contains a symlink or special file: %s", from)
		}
	}
	after, err := os.Lstat(source)
	if err != nil || !os.SameFile(before, after) {
		return errors.New("legacy directory changed during recovery")
	}
	return nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func validateRecoveredTree(root string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !st.IsDir() && !st.Mode().IsRegular() {
			return fmt.Errorf("recovered torrent contains a symlink or special file: %s", path)
		}
		return nil
	})
}

type recoveryEntry struct {
	path string
	info os.FileInfo
}

type recoveryCreated struct{ entries []recoveryEntry }

func (c *recoveryCreated) record(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	c.entries = append(c.entries, recoveryEntry{path, info})
	return nil
}

// Remove only the inodes created by this copy. os.Remove leaves any unknown
// or replaced entry in place, and a directory with unknown children survives.
func (c *recoveryCreated) remove() {
	for i := len(c.entries) - 1; i >= 0; i-- {
		entry := c.entries[i]
		current, err := os.Lstat(entry.path)
		if err == nil && os.SameFile(entry.info, current) && entry.info.Mode() == current.Mode() &&
			(entry.info.IsDir() || (entry.info.Size() == current.Size() && entry.info.ModTime().Equal(current.ModTime()))) {
			_ = os.Remove(entry.path)
		}
	}
}
