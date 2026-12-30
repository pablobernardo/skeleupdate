//go:build cgo && !ios

package skeleupdate

import (
	"context"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

// Set only in the isolated crash-test child. Both observations are under lock
// after rollback intent is synced and before it is confirmed.
var observeRollback func(currentSwitched bool)

func rollback(ctx context.Context, cfg InstallConfig, fromTag, toTag string) error {
	policy := cfg.preparedPolicy()
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx installation.Transaction) error {
		return tx.Rollback(ctx, policy, fromTag, toTag, ErrRollbackUnavailable, observeRollback)
	})
}
