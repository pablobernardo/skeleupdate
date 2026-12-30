package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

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
	home, err := installation.NewScratch(tx.homeParent, tx.device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, home.Close()) }()
	dir := home.Dir()
	if err := installation.LockDirectory(dir); err != nil {
		return err
	}
	cfg := tx.cfg
	if err := tx.checkEnrollmentNames(dir.Name()); err != nil {
		return err
	}
	for _, name := range []string{"state", "versions"} {
		if err := unix.Mkdirat(int(dir.Fd()), name, 0700); err != nil {
			return err
		}
	}
	tag := policy.Tag
	record := installationRecord{Schema: 2, Product: cfg.Product, Home: cfg.Home, Launcher: cfg.Launcher, Executable: cfg.Executable, Pending: tag}
	if err := installation.StageVersion(ctx, dir, tx.device, policy, acquire, acquisitionErrors(), nil); err != nil {
		return err
	}
	if err := writeInstallationRecord(cfg, dir.Name(), tx.device, record); err != nil {
		return err
	}
	if err := unix.Symlinkat(filepath.Join("versions", tag), int(dir.Fd()), "current"); err != nil {
		return err
	}
	if err := dir.Sync(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := installation.RequireVacantEntry(tx.launcherParent, filepath.Base(cfg.Launcher)); err != nil {
		return err
	}
	if err := home.PublishSibling(filepath.Base(cfg.Home)); err != nil {
		return err
	}
	tx.home = dir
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
	return installation.StageVersion(ctx, tx.home, tx.device, policy, installation.RemoteRelease(transport, acquisitionErrors()), acquisitionErrors(), func() error {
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
	dir, err := installation.OpenWritableDirectory(filepath.Join(home, "state"), device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	return persistInstallationRecord(cfg, dir, record)
}
