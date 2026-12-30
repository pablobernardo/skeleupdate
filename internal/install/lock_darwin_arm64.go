package install

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// LockDirectory acquires a nonblocking exclusive lock on the directory descriptor.
func LockDirectory(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("skeleupdate: lock installation directory %q: %w", f.Name(), err)
	}
	return nil
}

// OpenDirectory opens a physical directory without following its final component.
func OpenDirectory(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a physical directory: %w", path, ErrLayout)
	}
	return os.OpenFile(path, PreparationDirFlags, 0)
}

// OpenWritableDirectory opens and checks a physical directory on the given volume.
func OpenWritableDirectory(path string, device int32) (*os.File, error) {
	f, err := OpenDirectory(path)
	if err != nil {
		return nil, err
	}
	if err := CheckDirectory(path, f, device); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// CheckDirectory checks the descriptor's identity, volume and writable directory policy.
func CheckDirectory(path string, f *os.File, device int32) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if err := SamePreparationEntry(path, info); err != nil {
		return err
	}
	return CheckPreparationEntry(f, info, os.ModeDir, 0700, device)
}
