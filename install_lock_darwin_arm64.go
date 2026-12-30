package skeleupdate

import (
	"context"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

func withLockedInstallation(ctx context.Context, cfg InspectConfig, use func(installation.Transaction) error) error {
	return installation.WithTransaction(ctx, installation.Layout(cfg), acquisitionErrors(), use)
}
