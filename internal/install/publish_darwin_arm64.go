package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// stageVersion keeps release acquisition and the unpublished version out of
// versions/ until they are ready. For an update, sync the intent before publication.
// The transaction holds exclusion on Home and owns the root error bindings.
func (tx *transactionState) stageVersion(ctx context.Context, home *os.File, policy PreparedPolicy, acquire AcquireRelease, intent func() error) (err error) {
	versions, err := openWritableDirectory(filepath.Join(home.Name(), "versions"), tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, versions.Close()) }()
	tag := policy.Tag
	if err := requireVacantEntry(versions, tag); err != nil {
		return err
	}
	scratch, err := newScratch(home, tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, scratch.close()) }()
	if _, err := PrepareVersion(ctx, scratch.dir.Name(), policy, acquire, tx.errs); err != nil {
		return err
	}
	if err := syncPreparedVersion(scratch.dir, policy, tx.device); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if intent != nil {
		// Do not record intent for a collision noticed during preparation.
		// The exclusive rename still guards the post-intent window.
		if err := requireVacantEntry(versions, tag); err != nil {
			return err
		}
		if err := intent(); err != nil {
			return err
		}
	}
	if err := publishInstallationEntry(scratch.dir, tag, versions, tag); err != nil {
		return err
	}
	return errors.Join(versions.Sync(), scratch.dir.Sync())
}

// requireVacantEntry checks a child name without following a symlink.
func requireVacantEntry(parent *os.File, name string) error {
	var info unix.Stat_t
	err := unix.Fstatat(int(parent.Fd()), name, &info, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, syscall.ENOENT) {
		return nil
	}
	if err == nil {
		err = os.ErrExist
	}
	return &os.PathError{Op: "require vacant installation entry", Path: filepath.Join(parent.Name(), name), Err: err}
}

func publishInstallationEntry(from *os.File, source string, to *os.File, target string) error {
	if err := unix.RenameatxNp(int(from.Fd()), source, int(to.Fd()), target, unix.RENAME_EXCL); err != nil {
		return &os.LinkError{Op: "publish installation entry exclusively", Old: filepath.Join(from.Name(), source), New: filepath.Join(to.Name(), target), Err: err}
	}
	return nil
}

// scratch owns a private sibling directory and its open descriptor.
type scratch struct {
	parent, dir         *os.File
	parentInfo, created os.FileInfo
	published           bool // Only a private sibling Home can transfer ownership.
}

// newScratch creates a checked private directory beneath a borrowed parent.
// The caller must hold exclusion and close the scratch before the parent.
func newScratch(parent *os.File, device int32) (*scratch, error) {
	info, err := parent.Stat()
	if err != nil {
		return nil, err
	}
	if err := checkDirectory(parent.Name(), parent, device); err != nil {
		return nil, err
	}
	path, err := os.MkdirTemp(parent.Name(), ".skeleupdate-")
	if err != nil {
		return nil, err
	}
	created, err := os.Lstat(path)
	if err != nil {
		return nil, err // No proven identity to remove.
	}
	dir, err := openWritableDirectory(path, device)
	if err != nil {
		return nil, errors.Join(err, removePreparationDir(parent.Name(), info, path, created))
	}
	scratch := &scratch{parent: parent, dir: dir, parentInfo: info, created: created}
	opened, err := dir.Stat()
	if err != nil {
		return nil, errors.Join(err, scratch.close())
	}
	if !os.SameFile(opened, created) {
		return nil, errors.Join(errPreparationChanged, dir.Close())
	}
	if opened.Mode().Perm() != 0700 {
		return nil, errors.Join(os.ErrPermission, scratch.close())
	}
	return scratch, nil
}

// publishSibling renames the private directory exclusively within its parent.
// The caller syncs the parent before allowing the next transition.
func (s *scratch) publishSibling(name string) error {
	if err := samePreparationEntry(s.dir.Name(), s.created); err != nil {
		return err
	}
	if err := publishInstallationEntry(s.parent, filepath.Base(s.dir.Name()), s.parent, name); err != nil {
		return err
	}
	s.published = true
	return nil
}

// close cleans up unpublished scratch and closes its descriptor in all cases.
func (s *scratch) close() error {
	var err error
	if !s.published {
		err = removePreparationDir(s.parent.Name(), s.parentInfo, s.dir.Name(), s.created)
		if err == nil {
			err = s.parent.Sync()
		}
	}
	return errors.Join(err, s.dir.Close())
}
