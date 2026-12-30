package skeleupdate

import (
	"context"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

// lockedInstallation adapts the private transaction to root workflow decisions.
type lockedInstallation struct{ installation.Transaction }

func withLockedInstallation(ctx context.Context, cfg InspectConfig, use func(*lockedInstallation) error) error {
	return installation.WithTransaction(ctx, installation.Layout(cfg), acquisitionErrors(), func(tx installation.Transaction) error {
		return use(&lockedInstallation{tx})
	})
}

func (tx *lockedInstallation) validate(ctx context.Context, policy installation.PreparedPolicy) (installation.Record, InstallationStatus, error) {
	return tx.validateForActivation(ctx, policy, false)
}

func (tx *lockedInstallation) validateForActivation(ctx context.Context, policy installation.PreparedPolicy, recovering bool) (installation.Record, InstallationStatus, error) {
	record, status, err := tx.Validate(ctx, policy, recovering)
	return record, publicInstallationStatus(status), err
}
