package skeleupdate

import (
	"context"
	"net/http"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

func withLockedInstallation(ctx context.Context, cfg InspectConfig, use func(installation.Transaction) error) error {
	return installation.WithTransaction(ctx, installation.Layout(cfg), acquisitionErrors(), use)
}

func withInstallationPublication(ctx context.Context, cfg InspectConfig, policy installation.PreparedPolicy, expected *string, transport http.RoundTripper, next func(installation.Transaction) error) error {
	return installation.WithPublication(ctx, installation.Layout(cfg), policy, expected, transport, publicationErrors(), observeUpdatePublication, next)
}

func publicationErrors() installation.PublicationErrors {
	return installation.PublicationErrors{
		Acquisition:       acquisitionErrors(),
		InvalidVersion:    &ErrInvalidVersion,
		UpdateUnavailable: &ErrUpdateUnavailable,
		ActiveChanged:     &ErrActiveChanged,
	}
}

// Set only in the isolated crash-test child. Both observations are under lock
// after staging is synced and before the version is published.
var observeUpdatePublication func(intentSynced bool)
