package skeleupdate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

const preparationDirFlags = syscall.O_NOFOLLOW | syscall.O_DIRECTORY

var errPreparationChanged = errors.New("skeleupdate: preparation directory identity changed")

// Bound by the Darwin ACL bridge in cgo builds. Without it, fail before any
// filesystem access rather than assuming mode bits describe effective access.
var preparationACL func(int) error

// withPreparationDir borrows a private directory for use, never to activate an
// installation. The callback must finish all workspace I/O before returning and
// leave the directory itself in place. As in Inspect, ancestors must be trusted
// and stable. Exclusion is cooperative: all writers must lock the same Home
// inode and leave it in place. Hostile same-UID processes and elevated callers
// are outside the contract.
func withPreparationDir(cfg InspectConfig, use func(string) error) (err error) {
	if preparationACL == nil || os.Geteuid() == 0 || os.Geteuid() != os.Getuid() || os.Getegid() != os.Getgid() {
		return errors.ErrUnsupported
	}
	if use == nil {
		return ErrInvalidConfig
	}
	if err := inspectManagedPreparation(cfg); err != nil {
		return err
	}

	home, err := os.OpenFile(cfg.Home, preparationDirFlags, 0)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, home.Close()) }() // Closing releases flock after cleanup.
	if err := syscall.Flock(int(home.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("skeleupdate: lock preparation home: %w", err)
	}
	homeInfo, err := home.Stat()
	if err != nil {
		return err
	}
	if err := validatePreparationLayout(cfg, home, homeInfo); err != nil {
		return err
	}

	dir, err := os.MkdirTemp(cfg.Home, ".prepare-")
	if err != nil {
		return err
	}
	created, err := os.Lstat(dir)
	if err != nil {
		return err // No proven identity to remove.
	}
	var workspace *os.File
	defer func() {
		removeErr := removePreparationDir(cfg.Home, homeInfo, dir, created)
		if workspace != nil {
			removeErr = errors.Join(removeErr, workspace.Close())
		}
		err = errors.Join(err, removeErr)
	}()

	workspace, err = os.OpenFile(dir, preparationDirFlags, 0)
	if err != nil {
		return err
	}
	info, err := workspace.Stat()
	if err != nil {
		return err
	}
	// Keep the opened inode alive through cleanup so deletion and recreation
	// by the callback cannot make a replacement compare equal via inode reuse.
	if !os.SameFile(info, created) {
		return fmt.Errorf("%w: %q", errPreparationChanged, dir)
	}
	if info.Mode().Perm() != 0700 {
		return fmt.Errorf("skeleupdate: workspace is not private and accessible: %q: %w", dir, os.ErrPermission)
	}
	if err := checkPreparationEntry(workspace, info, os.ModeDir, 0700, preparationDevice(homeInfo)); err != nil {
		return err
	}
	if err := validatePreparationLayout(cfg, home, homeInfo); err != nil {
		return err
	}
	if err := samePreparationEntry(dir, info); err != nil {
		return err
	}
	return use(dir)
}

func inspectManagedPreparation(cfg InspectConfig) error {
	status, err := Inspect(cfg)
	if err == nil && status != Managed {
		return errInstallationLayout
	}
	return err
}

func validatePreparationLayout(cfg InspectConfig, home *os.File, locked os.FileInfo) error {
	if err := samePreparationEntry(cfg.Home, locked); err != nil {
		return err
	}
	info, err := home.Stat()
	if err != nil {
		return err
	}
	device := preparationDevice(info)
	if err := checkPreparationEntry(home, info, os.ModeDir, 0700, device); err != nil {
		return err
	}
	state, versions := filepath.Join(cfg.Home, "state"), filepath.Join(cfg.Home, "versions")
	for _, dir := range []string{state, versions} {
		if err := validatePreparationEntry(dir, os.ModeDir, 0500, device); err != nil {
			return err
		}
	}
	if err := validatePreparationEntry(filepath.Join(state, "installation.json"), 0, 0400, device); err != nil {
		return err
	}
	record, err := readInstallationRecord(cfg)
	if err != nil {
		return err
	}
	active := filepath.Join(versions, record.Active)
	if err := validatePreparationEntry(active, os.ModeDir, 0500, device); err != nil {
		return err
	}
	if err := validatePreparationEntry(filepath.Join(active, cfg.Executable), 0, 0400, device); err != nil {
		return err
	}
	return inspectManagedPreparation(cfg)
}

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
