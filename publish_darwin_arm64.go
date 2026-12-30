package skeleupdate

import (
	"context"
	"net/http"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

func withInstallationPublication(ctx context.Context, cfg InspectConfig, policy installation.PreparedPolicy, expected *string, transport http.RoundTripper, next func(installation.Transaction) error) error {
	errs := acquisitionErrors()
	return installation.WithPublication(ctx, installation.Layout(cfg), policy, expected, installation.RemoteRelease(transport, errs),
		errs, &ErrInvalidVersion, &ErrUpdateUnavailable, &ErrActiveChanged, observeUpdatePublication, next)
}

// Set only in the isolated crash-test child. Both observations are under lock
// after staging is synced and before the version is published.
var observeUpdatePublication func(intentSynced bool)
