package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
	"golang.org/x/sys/unix"
)

// RequireAbsentHome checks the enrollment-only precondition under exclusion.
func (t Transaction) RequireAbsentHome() error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	if tx.home != nil {
		return fmt.Errorf("skeleupdate: local enrollment requires an absent home: %w", os.ErrExist)
	}
	if err := RequireVacantEntry(tx.launcherParent, filepath.Base(tx.cfg.Launcher)); err != nil {
		return err
	}
	tx.phase = absent
	return nil
}

// OpenEnrollment locks and initializes a private sibling Home.
func (t Transaction) OpenEnrollment() error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	if tx.phase != absent || tx.scratch != nil {
		return ErrLayout
	}
	home, err := NewScratch(tx.homeParent, tx.device)
	if err != nil {
		return err
	}
	tx.scratch = home
	dir := home.Dir()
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
	tx.phase = enrollmentOpen
	return nil
}

// StageEnrollment prepares the selected version in the private Home.
func (t Transaction) StageEnrollment(ctx context.Context, policy PreparedPolicy, acquire AcquireRelease) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	if tx.phase != enrollmentOpen {
		return ErrLayout
	}
	if policy.Product != tx.cfg.Product || policy.Executable != tx.cfg.Executable {
		return *tx.errs.InvalidConfig
	}
	tx.phase = unvalidated
	if err := StageVersion(ctx, tx.scratch.Dir(), tx.device, policy, acquire, tx.errs, nil); err != nil {
		return err
	}
	tx.stagedTag, tx.phase = policy.Tag, enrollmentStaged
	return nil
}

// WriteInitialIntent syncs the initial record and current link before making Home visible.
func (t Transaction) WriteInitialIntent() error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	if tx.phase != enrollmentStaged {
		return ErrLayout
	}
	tx.phase = unvalidated
	dir := tx.scratch.Dir()
	tag := tx.stagedTag
	if err := writeInstallationRecord(tx.cfg, dir.Name(), tx.device, InitialPending(tx.cfg, tag), tx.errs.InvalidConfig); err != nil {
		return err
	}
	if err := unix.Symlinkat(filepath.Join("versions", tag), int(dir.Fd()), "current"); err != nil {
		return err
	}
	if err := dir.Sync(); err != nil {
		return err
	}
	tx.phase = enrollmentReady
	return nil
}

// PublishEnrollment exclusively renames the prepared Home and syncs its parent.
func (t Transaction) PublishEnrollment(ctx context.Context) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	if tx.phase != enrollmentReady {
		return ErrLayout
	}
	tx.phase = unvalidated
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := RequireVacantEntry(tx.launcherParent, filepath.Base(tx.cfg.Launcher)); err != nil {
		return err
	}
	if err := tx.scratch.PublishSibling(filepath.Base(tx.cfg.Home)); err != nil {
		return err
	}
	tx.home = tx.scratch.Dir()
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

// StageUpdate ties the intent to the authenticated version staged by the same
// operation. The existing crash observer runs before and after the intent sync.
func (t Transaction) StageUpdate(ctx context.Context, acquire AcquireRelease, observe func(bool)) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	policy := tx.policy
	if tx.phase != managed || semver.Compare(release.FullVersion(policy.Tag), release.FullVersion(tx.record.Active())) <= 0 {
		return ErrLayout
	}
	tx.phase = unvalidated
	return StageVersion(ctx, tx.home, tx.device, policy, acquire, tx.errs, func() error {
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
