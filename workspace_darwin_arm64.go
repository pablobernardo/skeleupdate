package skeleupdate

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const preparationDirFlags = syscall.O_NOFOLLOW | syscall.O_DIRECTORY

var errPreparationChanged = errors.New("skeleupdate: preparation directory identity changed")

// Bound by the Darwin ACL bridge in cgo builds. Without it, fail before any
// filesystem access rather than assuming mode bits describe effective access.
var preparationACL func(int) error

func validatePreparationEntry(path string, kind, required os.FileMode, device int32) error {
	before, err := installationEntry(path, kind)
	if err != nil {
		return err
	}
	flags := syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	if kind == os.ModeDir {
		flags |= syscall.O_DIRECTORY
	}
	f, err := os.OpenFile(path, flags, 0)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err == nil && !os.SameFile(info, before) {
		err = fmt.Errorf("%w: %q", errPreparationChanged, path)
	}
	if err == nil {
		err = checkPreparationEntry(f, info, kind, required, device)
	}
	return errors.Join(err, f.Close())
}

func preparationDevice(info os.FileInfo) int32 { return info.Sys().(*syscall.Stat_t).Dev }

func checkPreparationEntry(f *os.File, info os.FileInfo, kind, required os.FileMode, device int32) error {
	fd := int(f.Fd())
	var fs unix.Statfs_t
	if err := unix.Fstatfs(fd, &fs); err != nil {
		return fmt.Errorf("skeleupdate: stat preparation volume for %q: %w", f.Name(), err)
	}
	if preparationDevice(info) != device || fs.Flags&unix.MNT_LOCAL == 0 ||
		fs.Flags&(unix.MNT_IGNORE_OWNERSHIP|unix.MNT_RDONLY) != 0 ||
		unix.ByteSliceToString(fs.Fstypename[:]) != "apfs" {
		return fmt.Errorf("skeleupdate: preparation requires one local writable APFS volume with ownership enabled: %q: %w", f.Name(), errors.ErrUnsupported)
	}

	stat := info.Sys().(*syscall.Stat_t)
	mode := info.Mode()
	if stat.Uid != uint32(os.Geteuid()) || mode.Type() != kind ||
		mode.Perm()&required != required || mode.Perm()&0022 != 0 ||
		mode&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 ||
		stat.Flags&(unix.UF_IMMUTABLE|unix.SF_IMMUTABLE|unix.UF_APPEND|unix.SF_APPEND|unix.SF_NOUNLINK) != 0 {
		return fmt.Errorf("skeleupdate: unsafe owner, mode or flags for %q: %w", f.Name(), os.ErrPermission)
	}
	if err := preparationACL(fd); err != nil {
		return fmt.Errorf("skeleupdate: check preparation ACL for %q: %w", f.Name(), err)
	}
	return nil
}

func samePreparationEntry(path string, want os.FileInfo) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(info, want) {
		return fmt.Errorf("%w: %q", errPreparationChanged, path)
	}
	return nil
}

func removePreparationDir(home string, locked os.FileInfo, dir string, created os.FileInfo) error {
	// Do not find a moved directory or touch its replacement. The trusted,
	// stable parent and exclusion contract covers the check-to-remove interval.
	if err := samePreparationEntry(home, locked); err != nil {
		return err
	}
	if err := samePreparationEntry(dir, created); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
