package media

import (
	"errors"
	"os"
	"path/filepath"
)

var (
	ErrPath     = errors.New("unsafe media path")
	ErrChanged  = errors.New("source file changed")
	ErrConflict = errors.New("target already exists")
)

func inspect(root, path string) (os.FileInfo, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsAbs(root) || !filepath.IsLocal(rel) || !supported(path) || filepath.Clean(path) != path {
		return nil, ErrPath
	}

	for p := path; ; p = filepath.Dir(p) {
		fi, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if fi.Mode()&os.ModeSymlink != 0 || reparse(fi) {
			return nil, ErrPath
		}
		if p == path && !fi.Mode().IsRegular() {
			return nil, ErrPath
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	// On Windows Lstat loads the file ID lazily. Capture it now from the handle.
	f, err := os.Open(path) //nolint:gosec // G304: path was validated component-by-component above
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Stat()
}

func (f File) check() error {
	info, err := inspect(f.Root, f.Path)
	if err != nil {
		return err
	}
	if f.info == nil || !os.SameFile(f.info, info) || info.Size() != f.info.Size() || !info.ModTime().Equal(f.info.ModTime()) {
		return ErrChanged
	}
	if info.Mode().Perm()&0o222 == 0 {
		return os.ErrPermission
	}
	return nil
}
