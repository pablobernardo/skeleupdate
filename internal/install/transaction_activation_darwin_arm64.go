package install

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Activate shares the offline transition between publication and recovery.
// It excludes other transaction operations through validation and confirmation.
func (t Transaction) Activate(ctx context.Context, policy PreparedPolicy, recovering bool) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	return tx.activate(ctx, policy, recovering)
}

func (tx *transactionState) activate(ctx context.Context, policy PreparedPolicy, recovering bool) error {
	record, status, err := tx.validate(ctx, policy, recovering, "", "", nil)
	if err != nil {
		return err
	}
	switch status {
	case Managed:
		return nil
	case RecoveryRequired:
	default:
		return ErrLayout
	}
	if record.RollbackPending() {
		return tx.recoverRollback(record)
	}
	if record.Active() == "" {
		if err := tx.activateInitialLauncher(recovering); err != nil {
			return err
		}
		return tx.confirmIntent(record)
	}
	present, err := tx.switchCurrent(record)
	if err != nil {
		return err
	}
	if !present {
		if !recovering {
			return ErrLayout
		}
		// Cancel only the intent, never adopt or delete staging.
		return tx.cancelIntent(record)
	}
	return tx.confirmActivation(record)
}

// Rollback exchanges the verified, explicitly approved pair. A failure
// after intent leaves it for Recover, which will not retry the switch.
// The observer runs while other transaction operations are excluded.
func (t Transaction) Rollback(ctx context.Context, policy PreparedPolicy, from, to string, unavailable error, observe func(bool)) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	record, err := tx.validateRollback(ctx, policy, from, to, unavailable)
	if err != nil {
		return err
	}
	record, err = tx.beginRollback(record)
	if err != nil {
		return err
	}
	if observe != nil {
		observe(false)
	}
	if present, err := tx.switchCurrent(record); err != nil {
		return err
	} else if !present {
		return ErrLayout
	}
	if observe != nil {
		observe(true)
	}
	return tx.confirmIntent(record)
}

// ActivateInitialLauncher creates or reconciles the configured launcher.
func (t Transaction) ActivateInitialLauncher(recovering bool) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	return tx.activateInitialLauncher(recovering)
}

func (tx *transactionState) activateInitialLauncher(recovering bool) error {
	if tx.phase != initialIntent || recovering != tx.recovering {
		return ErrLayout
	}
	tx.phase = unvalidated
	// Recovery may have arrived after Home was renamed but before its parent
	// was synced. Make that boundary precede publication of the launcher.
	if err := tx.homeParent.Sync(); err != nil {
		return err
	}
	parent := int(tx.launcherParent.Fd())
	name := filepath.Base(tx.cfg.Launcher)
	target := filepath.Join(tx.cfg.Home, "current", tx.cfg.Executable)
	err := unix.Symlinkat(target, parent, name)
	if recovering && errors.Is(err, os.ErrExist) {
		buf := make([]byte, len(target)+1)
		n, readErr := unix.Readlinkat(parent, name, buf)
		if readErr != nil {
			return fmt.Errorf("skeleupdate: read existing launcher: %w", readErr)
		}
		if string(buf[:n]) != target {
			return ErrLayout
		}
		err = nil
	}
	if err != nil {
		return &os.LinkError{Op: "create installation launcher", Old: target, New: tx.cfg.Launcher, Err: err}
	}
	// Also sync when recovering an exact launcher left by an interrupted call.
	if err := tx.launcherParent.Sync(); err != nil {
		return err
	}
	tx.phase = confirmIntent
	return nil
}

// recoverRollback reconciles only the visible side of a verified intent.
func (tx *transactionState) recoverRollback(record Record) error {
	confirm, err := tx.rollbackCurrent(record)
	if err != nil {
		return err
	}
	if confirm {
		return tx.confirmIntent(record)
	}
	return tx.cancelIntent(record)
}

func (tx *transactionState) rollbackCurrent(record Record) (confirm bool, err error) {
	if tx.record != record || tx.phase != rollbackRecovery {
		return false, ErrLayout
	}
	current, err := os.Readlink(filepath.Join(tx.cfg.Home, "current"))
	if err != nil {
		return false, err
	}
	switch current {
	case filepath.Join("versions", record.Active()):
		tx.phase = cancelIntent
		return false, nil
	case filepath.Join("versions", record.Previous()):
		tx.phase = confirmIntent
		return true, nil
	default:
		return false, ErrLayout
	}
}

// BeginRollback syncs intent for the verified, explicitly approved pair.
func (t Transaction) BeginRollback(record Record) (Record, error) {
	tx, err := t.enter()
	if err != nil {
		return Record{}, err
	}
	defer tx.mu.Unlock()
	return tx.beginRollback(record)
}

func (tx *transactionState) beginRollback(record Record) (Record, error) {
	if tx.record != record || tx.phase != rollbackAuthorized {
		return Record{}, ErrLayout
	}
	tx.phase = unvalidated
	intent := record.BeginRollback()
	if err := writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, intent, tx.errs.InvalidConfig); err != nil {
		return Record{}, err
	}
	tx.record, tx.phase = intent, rollbackIntent
	return intent, nil
}

// SwitchCurrent switches to the verified target. A pending update can instead
// be absent; only a transaction validated for recovery can then cancel it.
func (t Transaction) SwitchCurrent(record Record) (present bool, err error) {
	tx, err := t.enter()
	if err != nil {
		return false, err
	}
	defer tx.mu.Unlock()
	return tx.switchCurrent(record)
}

func (tx *transactionState) switchCurrent(record Record) (present bool, err error) {
	if tx.record != record || (tx.phase != updateIntent && tx.phase != rollbackIntent) {
		return false, ErrLayout
	}
	phase := tx.phase
	tx.phase = unvalidated
	if phase == updateIntent {
		versions, err := OpenWritableDirectory(filepath.Join(tx.cfg.Home, "versions"), tx.device)
		if err != nil {
			return false, err
		}
		tx.versions = versions
		if vacancy := RequireVacantEntry(versions, record.Pending()); vacancy == nil {
			if tx.recovering {
				tx.phase = cancelIntent
			}
			return false, nil
		} else if !errors.Is(vacancy, os.ErrExist) {
			return false, vacancy
		}
		// Publication may have stopped after the rename but before the sync.
		if err := versions.Sync(); err != nil {
			return false, err
		}
	}
	if err := tx.switchInstallationCurrent(record); err != nil {
		return false, err
	}
	tx.phase = confirmIntent
	return true, nil
}

func (tx *transactionState) switchInstallationCurrent(record Record) error {
	tag := record.Pending()
	if record.RollbackPending() {
		tag = record.Previous()
	}
	target := filepath.Join("versions", tag)
	current, err := os.Readlink(filepath.Join(tx.cfg.Home, "current"))
	if err != nil {
		return err
	}
	if current == target {
		return nil
	}
	if current != filepath.Join("versions", record.Active()) {
		return ErrLayout
	}
	fd := int(tx.home.Fd())
	tmp := ".current-" + rand.Text()
	if err := unix.Symlinkat(target, fd, tmp); err != nil {
		return fmt.Errorf("skeleupdate: stage current link: %w", err)
	}
	if err := unix.Renameat(fd, tmp, fd, "current"); err != nil {
		return errors.Join(fmt.Errorf("skeleupdate: replace current link: %w", err), unix.Unlinkat(fd, tmp, 0))
	}
	return nil
}

// cancelIntent drops only the validated intent, never staging or versions.
func (tx *transactionState) cancelIntent(record Record) error {
	if tx.record != record || tx.phase != cancelIntent {
		return ErrLayout
	}
	tx.phase = unvalidated
	return writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record.CancelIntent(), tx.errs.InvalidConfig)
}

// ConfirmIntent syncs Home even when an interrupted call already switched it.
func (t Transaction) ConfirmIntent(record Record) error {
	tx, err := t.enter()
	if err != nil {
		return err
	}
	defer tx.mu.Unlock()
	return tx.confirmIntent(record)
}

func (tx *transactionState) confirmIntent(record Record) error {
	if tx.record != record || tx.phase != confirmIntent {
		return ErrLayout
	}
	tx.phase = unvalidated
	if err := tx.home.Sync(); err != nil {
		return err
	}
	if err := writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record.ConfirmIntent(), tx.errs.InvalidConfig); err != nil {
		return err
	}
	if tx.versions != nil && record.Previous() != "" {
		tx.phase = retireEvidence
	}
	return nil
}

// confirmActivation confirms a switched update before retiring obsolete evidence.
func (tx *transactionState) confirmActivation(record Record) error {
	if err := tx.confirmIntent(record); err != nil {
		return err
	}
	if record.Previous() == "" {
		return nil
	}
	return tx.retireSupersededEvidence(record)
}

func (tx *transactionState) retireSupersededEvidence(record Record) error {
	if tx.record != record || tx.phase != retireEvidence {
		return ErrLayout
	}
	tx.phase = unvalidated
	if err := RetireEvidence(tx.versions, record.Previous(), tx.device); err != nil {
		return fmt.Errorf("skeleupdate: activation confirmed; retire evidence for %q: %w", record.Previous(), err)
	}
	return nil
}
