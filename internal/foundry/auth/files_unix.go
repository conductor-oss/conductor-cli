//go:build !windows

package auth

import (
	"errors"
	"os"
	"syscall"
)

// privatePath checks that an existing path is a regular file or directory,
// without symlinks, owned by the current user and inaccessible to others.
func privatePath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.IsDir() != directory || (!directory && !info.Mode().IsRegular()) {
		return errors.New("expected a regular file or directory, without symlinks")
	}
	if err = ownedByCaller(info); err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return errors.New("state directory and file must be accessible only to the current user")
	}
	return nil
}

func ownedByCaller(info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int64(stat.Uid) != int64(os.Getuid()) {
		return errors.New("state directory and file must be owned by the current user")
	}
	return nil
}

// secureDir makes the caller's own sessions directory owner-only before writing.
func secureDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.IsDir() && info.Mode().Perm()&0o077 != 0 && ownedByCaller(info) == nil {
		if err = os.Chmod(dir, 0o700); err != nil { //nolint:gosec // Directories need the execute bit; 0700 is owner-only.
			return err
		}
	}
	return privatePath(dir, true)
}

func replaceFile(from, to string) error { return os.Rename(from, to) }
