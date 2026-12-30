//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"errors"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

// Set only in the isolated crash-test child. Both observations are under lock
// after rollback intent is synced and before it is confirmed.
var observeRollback func(currentSwitched bool)

// rollback exchanges the confirmed pair without enrolling, staging or
// retiring anything. If a failure leaves intent visible, only Recover may
// reconcile that intent, without retrying the switch.
func rollback(ctx context.Context, cfg InstallConfig, fromTag, toTag string) error {
	policy := cfg.preparedPolicy()
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx *lockedInstallation) error {
		record, status, versions, err := tx.validateLayout(policy)
		if err != nil {
			return err
		}
		if status == Absent {
			return ErrRollbackUnavailable
		}
		// Close the proof directory before any mutation, including on refusal.
		if err := func() (err error) {
			defer func() { err = errors.Join(err, versions.Close()) }()
			if status != Managed || record.Previous() == "" || fromTag != record.Active() || toTag != record.Previous() {
				return ErrRollbackUnavailable
			}
			return installation.ReauthorizeVersions(ctx, versions, policy, record, acquisitionErrors())
		}(); err != nil {
			return err
		}
		record = record.BeginRollback()
		if err := writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record); err != nil {
			return err
		}
		if observeRollback != nil {
			observeRollback(false)
		}
		if err := tx.switchInstallationCurrent(record); err != nil {
			return err
		}
		if observeRollback != nil {
			observeRollback(true)
		}
		return tx.confirmActivation(record)
	})
}
