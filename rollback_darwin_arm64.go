//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"errors"
)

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
			if status != Managed || record.Previous == "" || fromTag != record.Active || toTag != record.Previous {
				return ErrRollbackUnavailable
			}
			return tx.reauthorizeVersions(ctx, versions, policy, record)
		}(); err != nil {
			return err
		}
		record.Rollback = true
		if err := writeInstallationRecord(tx.cfg, tx.cfg.Home, tx.device, record); err != nil {
			return err
		}
		if err := tx.switchInstallationCurrent(record); err != nil {
			return err
		}
		return tx.confirmActivation(record)
	})
}
