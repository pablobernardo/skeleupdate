//go:build cgo && !ios

package skeleupdate

import (
	"context"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

func recoverInstallation(ctx context.Context, cfg InstallConfig) error {
	policy := cfg.preparedPolicy()
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx installation.Transaction) error {
		return tx.Activate(ctx, policy, true)
	})
}
