package skeleupdate

import (
	"context"
	"errors"
	"path/filepath"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

// activate shares the offline transition between the publication continuation
// and recovery. The caller holds the parent and Home locks throughout.
func (tx *lockedInstallation) activate(ctx context.Context, policy installation.PreparedPolicy, recovering bool) error {
	record, status, err := tx.validateForActivation(ctx, policy, recovering)
	if err != nil {
		return err
	}
	switch status {
	case Managed:
		return nil
	case RecoveryRequired:
	default:
		return installation.ErrLayout
	}
	if record.RollbackPending() {
		return tx.recoverRollback(record)
	}
	if record.Active() == "" {
		if err := tx.ActivateInitialLauncher(recovering); err != nil {
			return err
		}
		return tx.ConfirmIntent(record)
	}
	if err := tx.switchInstallationCurrent(record); err != nil {
		if err != errUnpublishedUpdate {
			return err
		}
		if !recovering {
			return installation.ErrLayout
		}
		// Cancel only the intent, never adopt or delete staging.
		return tx.CancelIntent(record)
	}
	return tx.confirmAndRetireActivation(record)
}

func (tx *lockedInstallation) confirmAndRetireActivation(record installation.Record) error {
	if err := tx.ConfirmIntent(record); err != nil {
		return err
	}
	if record.Previous() != "" {
		return tx.RetireSupersededEvidence(record)
	}
	return nil
}

// recoverRollback never makes the switch: only a caller with an explicit
// pair may do that. Recovery preserves whichever verified side is visible.
func (tx *lockedInstallation) recoverRollback(record installation.Record) error {
	current, err := tx.RollbackCurrent(record)
	if err != nil {
		return err
	}
	switch current {
	case filepath.Join("versions", record.Active()):
		return tx.CancelIntent(record)
	case filepath.Join("versions", record.Previous()):
		return tx.ConfirmIntent(record)
	default:
		return installation.ErrLayout
	}
}

var errUnpublishedUpdate = errors.New("skeleupdate: pending version not yet published")

func (tx *lockedInstallation) switchInstallationCurrent(record installation.Record) error {
	present, err := tx.SwitchCurrent(record)
	if err == nil && !present {
		return errUnpublishedUpdate
	}
	return err
}
