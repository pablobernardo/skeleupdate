package install

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/pablobernardo/skeleupdate/internal/download"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
	"golang.org/x/sys/unix"
)

// PublicationErrors binds public acquisition and update failures. Update
// errors are read at the point of failure, not when the operation begins.
type PublicationErrors struct {
	Acquisition download.Errors

	InvalidVersion, UpdateUnavailable, ActiveChanged *error
}

// WithPublication prepares and publishes a pending version, then runs the
// optional continuation without releasing either lock. An error after a
// visible commit leaves that state for recovery.
func WithPublication(ctx context.Context, cfg Layout, policy PreparedPolicy, expected *string, transport http.RoundTripper, errs PublicationErrors, observe func(bool), next func(Transaction) error) error {
	if err := CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	if _, err := policy.PreparationLimit(errs.Acquisition); err != nil {
		return err
	}
	// Layout checks also run while opening Home, before the callback.
	// Never classify a later publication or activation failure as ineligibility.
	authorized := false
	err := WithTransaction(ctx, cfg, errs.Acquisition, func(t Transaction) error {
		record, status, err := t.Validate(ctx, policy, false)
		if err != nil {
			return err
		}
		if expected != nil {
			if status != Managed {
				return *errs.UpdateUnavailable
			}
			if record.Active() != *expected {
				return *errs.ActiveChanged
			}
		}
		if status == Managed {
			if semver.Compare(release.FullVersion(policy.Tag), release.FullVersion(record.Active())) <= 0 {
				return fmt.Errorf("skeleupdate: update must be strictly newer than the active version: %w", *errs.InvalidVersion)
			}
			authorized = true
		}
		if err := t.publishRemote(ctx, policy, transport, observe); err != nil || next == nil {
			return err
		}
		return next(t)
	})
	if expected != nil && !authorized && errors.Is(err, ErrLayout) {
		return errors.Join(*errs.UpdateUnavailable, err)
	}
	return err
}

// publishRemote prepares a release against the validated transaction phase.
func (t Transaction) publishRemote(ctx context.Context, policy PreparedPolicy, transport http.RoundTripper, observe func(bool)) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	acquire := RemoteRelease(transport, tx.errs)
	switch tx.phase {
	case absent:
		return tx.publishEnrollment(ctx, policy, acquire, false)
	case managed:
		return tx.stageUpdate(ctx, policy, acquire, observe)
	default:
		return ErrLayout
	}
}

// Enroll publishes only to an absent installation and activates it under the
// same exclusion. Its caller supplies the authenticated local acquisition.
func (t Transaction) Enroll(ctx context.Context, policy PreparedPolicy, acquire AcquireRelease) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	if err := tx.publishEnrollment(ctx, policy, acquire, true); err != nil {
		return err
	}
	return tx.activate(ctx, policy, false)
}

// publishEnrollment keeps all preparation private until the complete pending
// Home is ready for exclusive publication. The same lock follows that inode.
func (tx *transactionState) publishEnrollment(ctx context.Context, policy PreparedPolicy, acquire AcquireRelease, local bool) error {
	if local {
		if tx.home != nil {
			return fmt.Errorf("skeleupdate: local enrollment requires an absent home: %w", os.ErrExist)
		}
		if err := RequireVacantEntry(tx.launcherParent, filepath.Base(tx.cfg.Launcher)); err != nil {
			return err
		}
	} else if tx.phase != absent {
		return ErrLayout
	}
	if tx.scratch != nil {
		return ErrLayout
	}
	tx.phase = unvalidated
	home, err := NewScratch(tx.homeParent, tx.device)
	if err != nil {
		return err
	}
	tx.scratch = home
	dir := home.dir
	if err := LockDirectory(dir); err != nil {
		return err
	}
	if err := tx.checkEnrollmentNames(dir.Name()); err != nil {
		return err
	}
	for _, name := range []string{"state", "versions"} {
		if err := unix.Mkdirat(int(dir.Fd()), name, 0700); err != nil {
			return err
		}
	}
	if policy.Product != tx.cfg.Product || policy.Executable != tx.cfg.Executable {
		return *tx.errs.InvalidConfig
	}
	if err := tx.stageVersion(ctx, dir, policy, acquire, nil); err != nil {
		return err
	}
	tag := policy.Tag
	if err := writeInstallationRecord(tx.cfg, dir.Name(), tx.device, InitialPending(tx.cfg, tag), tx.errs.InvalidConfig); err != nil {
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
	if err := RequireVacantEntry(tx.launcherParent, filepath.Base(tx.cfg.Launcher)); err != nil {
		return err
	}
	if err := home.publishSibling(filepath.Base(tx.cfg.Home)); err != nil {
		return err
	}
	tx.home = dir
	return tx.homeParent.Sync()
}

// One case-insensitive or normalization-insensitive APFS entry cannot be both
// Home and Launcher. If they share a parent, let APFS compare the basenames in
// the empty private sibling rather than guessing its name equivalence rules.
func (tx *transactionState) checkEnrollmentNames(scratch string) error {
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
		return *tx.errs.InvalidConfig // The owner will clean the entire sibling.
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Remove(probe)
}

// stageUpdate ties the intent to the authenticated version staged by the same
// operation. The existing crash observer runs before and after the intent sync.
func (tx *transactionState) stageUpdate(ctx context.Context, policy PreparedPolicy, acquire AcquireRelease, observe func(bool)) error {
	tx.phase = unvalidated
	return tx.stageVersion(ctx, tx.home, policy, acquire, func() error {
		if observe != nil {
			observe(false)
		}
		if err := writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, tx.record.BeginUpdate(policy.Tag), tx.errs.InvalidConfig); err != nil {
			return err
		}
		if observe != nil {
			observe(true)
		}
		return nil
	})
}
