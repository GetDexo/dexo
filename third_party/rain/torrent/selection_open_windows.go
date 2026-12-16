package torrent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/cenkalti/rain/v2/internal/storage"
	"golang.org/x/sys/windows"
)

const (
	selectedFileOpened  = 1 // FILE_OPENED in IO_STATUS_BLOCK.Information.
	selectedFileCreated = 2 // FILE_CREATED in IO_STATUS_BLOCK.Information.
	selectedShare       = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE
)

type selectedAttributeTag struct {
	Attributes uint32
	ReparseTag uint32
}

// openSelectedFile resolves each component relative to a held directory handle.
// No path is reopened by name after validation, and handles deny rename/delete
// sharing while they are used to create descendants or write payload bytes.
func openSelectedFile(base storage.Storage, name string, size int64) (storage.File, bool, error) {
	if size < 0 {
		return nil, false, fmt.Errorf("negative selected file size")
	}
	parts, err := selectedComponents(name)
	if err != nil {
		return nil, false, err
	}
	root, err := openSelectedRoot(base.RootDir())
	if err != nil {
		return nil, false, err
	}
	defer windows.CloseHandle(root)
	parent := root
	for _, component := range parts[:len(parts)-1] {
		child, _, err := openSelectedRelative(parent, component, windows.FILE_GENERIC_READ|windows.FILE_GENERIC_WRITE, windows.FILE_ATTRIBUTE_DIRECTORY, windows.FILE_OPEN_IF, windows.FILE_DIRECTORY_FILE)
		if err != nil {
			return nil, false, err
		}
		if err := selectedHandleType(child, true); err != nil {
			windows.CloseHandle(child)
			return nil, false, err
		}
		if parent != root {
			windows.CloseHandle(parent)
		}
		parent = child
	}
	if parent != root {
		defer windows.CloseHandle(parent)
	}
	handle, action, err := openSelectedRelative(parent, parts[len(parts)-1], windows.FILE_GENERIC_READ|windows.FILE_GENERIC_WRITE, windows.FILE_ATTRIBUTE_NORMAL, windows.FILE_OPEN_IF, windows.FILE_NON_DIRECTORY_FILE)
	if err != nil {
		return nil, false, err
	}
	if err := selectedHandleType(handle, false); err != nil {
		windows.CloseHandle(handle)
		return nil, false, err
	}
	if action != selectedFileOpened && action != selectedFileCreated {
		windows.CloseHandle(handle)
		return nil, false, fmt.Errorf("unexpected selected file open action %d", action)
	}
	f := os.NewFile(uintptr(handle), parts[len(parts)-1])
	if f == nil {
		windows.CloseHandle(handle)
		return nil, false, fmt.Errorf("cannot wrap selected file handle")
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, false, err
	}
	if st.Size() != size {
		if err := f.Truncate(size); err != nil {
			f.Close()
			return nil, false, err
		}
	}
	return f, action == selectedFileOpened, nil
}

func selectedComponents(name string) ([]string, error) {
	if name == "" || filepath.IsAbs(name) || filepath.VolumeName(name) != "" || filepath.Clean(name) != name || strings.ContainsAny(name, "/:\x00") {
		return nil, fmt.Errorf("unsafe selected file path %q", name)
	}
	parts := strings.Split(name, string(os.PathSeparator))
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return nil, fmt.Errorf("unsafe selected file path %q", name)
		}
	}
	return parts, nil
}

func openSelectedRoot(root string) (windows.Handle, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return 0, err
	}
	// An NT-local drive path is required. Device and UNC forms are deliberately
	// rejected until their root semantics are tested on Windows CI.
	if len(absolute) < 3 || absolute[1] != ':' || absolute[2] != '\\' || !((absolute[0] >= 'A' && absolute[0] <= 'Z') || (absolute[0] >= 'a' && absolute[0] <= 'z')) {
		return 0, fmt.Errorf("selected torrent output requires a local Windows drive")
	}
	return openSelectedNTPath(0, `\??\`+absolute, windows.FILE_GENERIC_READ|windows.FILE_GENERIC_WRITE, windows.FILE_ATTRIBUTE_DIRECTORY, windows.FILE_OPEN, windows.FILE_DIRECTORY_FILE)
}

func openSelectedRelative(parent windows.Handle, component string, access, attributes, disposition, options uint32) (windows.Handle, uintptr, error) {
	return openSelectedNT(parent, component, access, attributes, disposition, options)
}

func openSelectedNTPath(parent windows.Handle, name string, access, attributes, disposition, options uint32) (windows.Handle, error) {
	h, _, err := openSelectedNT(parent, name, access, attributes, disposition, options)
	return h, err
}

func openSelectedNT(parent windows.Handle, name string, access, attributes, disposition, options uint32) (windows.Handle, uintptr, error) {
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return 0, 0, err
	}
	oa := windows.OBJECT_ATTRIBUTES{RootDirectory: parent, ObjectName: objectName, Attributes: windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var iosb windows.IO_STATUS_BLOCK
	var handle windows.Handle
	err = windows.NtCreateFile(&handle, access, &oa, &iosb, nil, attributes, selectedShare, disposition,
		options|windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_OPEN_REPARSE_POINT, 0, 0)
	if err != nil {
		return 0, 0, fmt.Errorf("open selected path component %q: %w", name, err)
	}
	if err := selectedHandleType(handle, options&windows.FILE_DIRECTORY_FILE != 0); err != nil {
		windows.CloseHandle(handle)
		return 0, 0, err
	}
	return handle, iosb.Information, nil
}

func selectedHandleType(handle windows.Handle, wantDir bool) error {
	var info selectedAttributeTag
	err := windows.GetFileInformationByHandleEx(handle, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
	if err != nil {
		return err
	}
	if info.Attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("selected path crosses a reparse point")
	}
	if (info.Attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != wantDir {
		return fmt.Errorf("selected path has unexpected file type")
	}
	return nil
}

func validateSelectionScratchDir(path string) error {
	h, err := openSelectedRoot(path)
	if err != nil {
		return err
	}
	return windows.CloseHandle(h)
}
