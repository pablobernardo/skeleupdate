//go:build cgo && !ios

package skeleupdate

import "context"

// Set only in the isolated crash-test child. Both observations are under lock
// after rollback intent is synced and before it is confirmed.
var observeRollback func(currentSwitched bool)

// rollback exchanges the confirmed pair without enrolling, staging or
// retiring anything. If a failure leaves intent visible, only Recover may
// reconcile that intent, without retrying the switch.
func rollback(ctx context.Context, cfg InstallConfig, fromTag, toTag string) error {
	policy := cfg.preparedPolicy()
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx *lockedInstallation) error {
		record, err := tx.ValidateRollback(ctx, policy, fromTag, toTag, ErrRollbackUnavailable)
		if err != nil {
			return err
		}
		record, err = tx.BeginRollback(record)
		if err != nil {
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
		return tx.ConfirmIntent(record)
	})
}
