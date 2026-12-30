package install

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"syscall"

	"github.com/pablobernardo/skeleupdate/internal/archive"
	"github.com/pablobernardo/skeleupdate/internal/download"
	"golang.org/x/sys/unix"
)

// CheckEvidenceSupport checks cancellation before rejecting unsupported callers or builds.
func CheckEvidenceSupport(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if preparationACL == nil || os.Geteuid() == 0 || os.Geteuid() != os.Getuid() || os.Getegid() != os.Getgid() {
		return errors.ErrUnsupported
	}
	return nil
}

// exactPreparedEntries reads the directory and rejects missing or unexpected entries.
func exactPreparedEntries(dir *os.File, want ...string) error {
	names, err := dir.Readdirnames(len(want) + 1)
	if err != nil && err != io.EOF {
		return err
	}
	if len(names) != len(want) {
		return fmt.Errorf("unexpected entries in %q: %w", dir.Name(), ErrLayout)
	}
	for _, name := range names {
		if !slices.Contains(want, name) {
			return fmt.Errorf("unexpected entry %q in %q: %w", name, dir.Name(), ErrLayout)
		}
	}
	return nil
}

// openPreparedEntry opens and validates a managed entry relative to its parent.
func openPreparedEntry(parent *os.File, name string, kind, mode os.FileMode, device int32) (*os.File, os.FileInfo, error) {
	f, info, err := openPreparationEntry(parent, name, kind)
	if err != nil {
		return nil, nil, err
	}
	if info.Mode().Perm() != mode || kind == 0 && info.Sys().(*syscall.Stat_t).Nlink != 1 {
		err = fmt.Errorf("unsafe mode or link count for %q: %w", name, os.ErrPermission)
	} else {
		err = CheckPreparationEntry(f, info, kind, mode, device)
	}
	if err != nil {
		return nil, nil, errors.Join(err, f.Close())
	}
	return f, info, nil
}

// openPreparationEntry opens a child relative to its parent descriptor.
// Names are single components validated by policy or fixed constants.
// Reject special files before opening and inspect the opened descriptor too.
// Never resolve a child through a named parent.
func openPreparationEntry(parent *os.File, name string, kind os.FileMode) (*os.File, os.FileInfo, error) {
	pfd := int(parent.Fd())
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	want := uint16(unix.S_IFREG)
	if kind == os.ModeDir {
		want = unix.S_IFDIR
		flags |= unix.O_DIRECTORY
	}
	var before unix.Stat_t
	if err := unix.Fstatat(pfd, name, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return nil, nil, fmt.Errorf("stat prepared %q: %w", name, err)
	}
	if before.Mode&unix.S_IFMT != want {
		return nil, nil, fmt.Errorf("unexpected type for %q: %w", name, ErrLayout)
	}
	fd, err := unix.Openat(pfd, name, flags, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("open prepared %q: %w", name, err)
	}
	f := os.NewFile(uintptr(fd), name)
	info, err := f.Stat()
	if err == nil {
		stat := info.Sys().(*syscall.Stat_t)
		if stat.Dev != before.Dev || stat.Ino != before.Ino || stat.Mode&unix.S_IFMT != want {
			err = fmt.Errorf("%w: %q", ErrPreparationChanged, name)
		}
	}
	if err != nil {
		return nil, nil, errors.Join(err, f.Close())
	}
	return f, info, nil
}

// readPreparedEntry reads a validated managed file within the given size limit.
// errs must bind the root sentinel pointers.
func readPreparedEntry(ctx context.Context, dir *os.File, name string, mode os.FileMode, limit int64, device int32, errs download.Errors) (_ []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, info, err := openPreparedEntry(dir, name, 0, mode, device)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return readSizedPreparation(ctx, f, info.Size(), limit, errs)
}

// readSizedPreparation reads the expected size plus at most one byte to detect changes.
// errs must bind the root sentinel pointers.
func readSizedPreparation(ctx context.Context, f *os.File, size, limit int64, errs download.Errors) ([]byte, error) {
	if size > limit {
		return nil, fmt.Errorf("read prepared %q: %w", f.Name(), *errs.DownloadTooLarge)
	}
	data := make([]byte, size+1)
	n, err := io.ReadFull(archive.WithContext(ctx, f), data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if int64(n) != size {
		return nil, fmt.Errorf("prepared %q changed size: %w", f.Name(), *errs.ChecksumMismatch)
	}
	return data[:n], ctx.Err()
}
