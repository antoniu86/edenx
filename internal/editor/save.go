package editor

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// writeFileAtomic replaces path with data so that a crash or a full disk
// never leaves a half-written file: it writes a temporary file next to it,
// flushes it to disk and renames it over the original.
//
// An existing file keeps its permissions, limited to maxPerm (and, where
// allowed, its owner); a new one gets newMode. A symlink keeps pointing at the same file, which
// is the one replaced. If the folder can't hold a temporary file, it falls
// back to writing the file in place.
func writeFileAtomic(path string, data []byte, newMode, maxPerm fs.FileMode) error {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	}

	mode := newMode
	info, err := os.Stat(target)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		mode = info.Mode().Perm() & maxPerm
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".eden-*")
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrPermission) && info != nil:
			return os.WriteFile(target, data, mode)
		case errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("folder %s does not exist", dir)
		case errors.Is(err, fs.ErrPermission):
			return fmt.Errorf("no permission to write in %s", dir)
		}
		return err
	}
	tmpName := tmp.Name()
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if info != nil {
		keepOwner(tmp, info)
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	done = true

	// Make the rename itself durable.
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}
