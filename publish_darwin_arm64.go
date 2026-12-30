package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"syscall"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
	"golang.org/x/sys/unix"
)

// withInstallationPublication prepares and publishes through the pending
// boundary only. The optional synchronous continuation runs under the same
// exclusion, allowing later activation without an unlock/relock gap. After
// any visible commit, an error leaves the published state for reconciliation.
func withInstallationPublication(ctx context.Context, cfg InspectConfig, policy installation.PreparedPolicy, expected *string, transport http.RoundTripper, next func(*lockedInstallation) error) error {
	if err := installation.CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	if _, err := policy.PreparationLimit(acquisitionErrors()); err != nil {
		return err
	}
	// Layout checks also run while opening Home, before the callback.
	// Never classify a later publication or activation failure as ineligibility.
	authorized := false
	err := withLockedInstallation(ctx, cfg, func(tx *lockedInstallation) error {
		record, status, err := tx.validate(ctx, policy)
		if err != nil {
			return err
		}
		if expected != nil {
			if status != Managed {
				return ErrUpdateUnavailable
			}
			if record.Active != *expected {
				return ErrActiveChanged
			}
		}
		switch status {
		case Absent:
			return tx.publishInitial(ctx, policy, installation.RemoteRelease(transport, acquisitionErrors()), next)
		case Managed:
			if semver.Compare(release.FullVersion(policy.Tag), release.FullVersion(record.Active)) <= 0 {
				return fmt.Errorf("skeleupdate: update must be strictly newer than the active version: %w", ErrInvalidVersion)
			}
			authorized = true
			if err := tx.publishUpdate(ctx, record, policy, transport); err != nil {
				return err
			}
			if next != nil {
				return next(tx)
			}
			return nil
		default:
			return installation.ErrLayout
		}
	})
	if expected != nil && !authorized && errors.Is(err, installation.ErrLayout) {
		return errors.Join(ErrUpdateUnavailable, err)
	}
	return err
}

func (tx *lockedInstallation) publishInitial(ctx context.Context, policy installation.PreparedPolicy, acquire installation.AcquireRelease, next func(*lockedInstallation) error) (err error) {
	home, err := newInstallationScratch(tx.homeParent, tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, home.close()) }()
	if err := lockInstallationDirectory(home.dir); err != nil {
		return err
	}
	cfg := tx.cfg
	if err := tx.checkEnrollmentNames(home.dir.Name()); err != nil {
		return err
	}
	for _, name := range []string{"state", "versions"} {
		if err := unix.Mkdirat(int(home.dir.Fd()), name, 0700); err != nil {
			return err
		}
	}
	tag := policy.Tag
	record := installationRecord{Schema: 2, Product: cfg.Product, Home: cfg.Home, Launcher: cfg.Launcher, Executable: cfg.Executable, Pending: tag}
	if err := stageInstallationVersion(ctx, home.dir, tx.device, policy, acquire, nil); err != nil {
		return err
	}
	if err := writeInstallationRecord(cfg, home.dir.Name(), tx.device, record); err != nil {
		return err
	}
	if err := unix.Symlinkat(filepath.Join("versions", tag), int(home.dir.Fd()), "current"); err != nil {
		return err
	}
	if err := home.dir.Sync(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := requireInstallationVacancy(tx.launcherParent, filepath.Base(cfg.Launcher)); err != nil {
		return err
	}
	if err := installation.SamePreparationEntry(home.dir.Name(), home.created); err != nil {
		return err
	}
	if err := publishInstallationEntry(tx.homeParent, filepath.Base(home.dir.Name()), tx.homeParent, filepath.Base(cfg.Home)); err != nil {
		return err
	}
	home.published = true
	tx.home = home.dir
	if err := tx.homeParent.Sync(); err != nil {
		return err
	}
	if next != nil {
		return next(tx)
	}
	return nil
}

// One case-insensitive or normalization-insensitive APFS entry cannot be both
// Home and Launcher. If they share a parent, let APFS compare the basenames in
// the empty private sibling rather than guessing its name equivalence rules.
func (tx *lockedInstallation) checkEnrollmentNames(scratch string) error {
	homeParent, err := tx.homeParent.Stat()
	if err != nil {
		return err
	}
	launcherParent, err := tx.launcherParent.Stat()
	if err != nil || !os.SameFile(homeParent, launcherParent) {
		return err
	}
	probe := filepath.Join(scratch, filepath.Base(tx.cfg.Home))
	if err := os.Mkdir(probe, 0700); err != nil {
		return err
	}
	_, err = os.Lstat(filepath.Join(scratch, filepath.Base(tx.cfg.Launcher)))
	if err == nil {
		return ErrInvalidConfig // The owner will clean the entire sibling.
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Remove(probe)
}

// Set only in the isolated crash-test child. Both observations are under lock
// after staging is synced and before the version is published.
var observeUpdatePublication func(intentSynced bool)

func (tx *lockedInstallation) publishUpdate(ctx context.Context, record installationRecord, policy installation.PreparedPolicy, transport http.RoundTripper) error {
	record.Pending = policy.Tag
	return stageInstallationVersion(ctx, tx.home, tx.device, policy, installation.RemoteRelease(transport, acquisitionErrors()), func() error {
		if observeUpdatePublication != nil {
			observeUpdatePublication(false)
		}
		if err := writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record); err != nil {
			return err
		}
		if observeUpdatePublication != nil {
			observeUpdatePublication(true)
		}
		return nil
	})
}

func writeInstallationRecord(cfg InspectConfig, home string, device int32, record installationRecord) (err error) {
	dir, err := openWritableInstallationDirectory(filepath.Join(home, "state"), device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	return persistInstallationRecord(cfg, dir, record)
}

// Keep release acquisition and the unpublished version out of versions/ until
// they are ready. For an update, sync the intent before exclusive publication.
func stageInstallationVersion(ctx context.Context, home *os.File, device int32, policy installation.PreparedPolicy, acquire installation.AcquireRelease, intent func() error) (err error) {
	versions, err := openWritableInstallationDirectory(filepath.Join(home.Name(), "versions"), device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, versions.Close()) }()
	tag := policy.Tag
	if err := requireInstallationVacancy(versions, tag); err != nil {
		return err
	}
	scratch, err := newInstallationScratch(home, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, scratch.close()) }()
	if _, err := installation.PrepareVersion(ctx, scratch.dir.Name(), policy, acquire, acquisitionErrors()); err != nil {
		return err
	}
	if err := installation.SyncPreparedVersion(scratch.dir, policy, device); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if intent != nil {
		// Do not record intent for a collision noticed during preparation.
		// The exclusive rename still guards the post-intent window.
		if err := requireInstallationVacancy(versions, tag); err != nil {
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

func requireInstallationVacancy(parent *os.File, name string) error {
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

type installationScratch struct {
	parent, dir         *os.File
	parentInfo, created os.FileInfo
	published           bool // Only a private sibling Home can transfer ownership.
}

func newInstallationScratch(parent *os.File, device int32) (*installationScratch, error) {
	info, err := parent.Stat()
	if err != nil {
		return nil, err
	}
	if err := checkInstallationDirectory(parent.Name(), parent, device); err != nil {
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
	dir, err := openWritableInstallationDirectory(path, device)
	if err != nil {
		return nil, errors.Join(err, installation.RemovePreparationDir(parent.Name(), info, path, created))
	}
	scratch := &installationScratch{parent: parent, dir: dir, parentInfo: info, created: created}
	opened, err := dir.Stat()
	if err != nil {
		return nil, errors.Join(err, scratch.close())
	}
	if !os.SameFile(opened, created) {
		return nil, errors.Join(installation.ErrPreparationChanged, dir.Close())
	}
	if opened.Mode().Perm() != 0700 {
		return nil, errors.Join(os.ErrPermission, scratch.close())
	}
	return scratch, nil
}

func (s *installationScratch) close() error {
	var err error
	if !s.published {
		err = installation.RemovePreparationDir(s.parent.Name(), s.parentInfo, s.dir.Name(), s.created)
		if err == nil {
			err = s.parent.Sync()
		}
	}
	return errors.Join(err, s.dir.Close())
}
