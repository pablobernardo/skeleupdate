package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

// withInstallationPublication prepares and publishes through the pending
// boundary only. The optional synchronous continuation runs under the same
// exclusion, allowing later activation without an unlock/relock gap. After
// any visible commit, an error leaves the published state for reconciliation.
func withInstallationPublication(ctx context.Context, cfg InspectConfig, policy installation.PreparedPolicy, expected *string, transport http.RoundTripper, next func(*lockedInstallation) error) error {
	if err := installation.CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	if _, err := policy.PreparationLimit(acquisitionErrors()); err != nil {
		return err
	}
	// Layout checks also run while opening Home, before the callback.
	// Never classify a later publication or activation failure as ineligibility.
	authorized := false
	err := withLockedInstallation(ctx, cfg, func(tx *lockedInstallation) error {
		record, status, err := tx.validate(ctx, policy)
		if err != nil {
			return err
		}
		if expected != nil {
			if status != Managed {
				return ErrUpdateUnavailable
			}
			if record.Active() != *expected {
				return ErrActiveChanged
			}
		}
		switch status {
		case Absent:
			return tx.publishInitial(ctx, policy, installation.RemoteRelease(transport, acquisitionErrors()), next)
		case Managed:
			if semver.Compare(release.FullVersion(policy.Tag), release.FullVersion(record.Active())) <= 0 {
				return fmt.Errorf("skeleupdate: update must be strictly newer than the active version: %w", ErrInvalidVersion)
			}
			authorized = true
			if err := tx.StageUpdate(ctx, installation.RemoteRelease(transport, acquisitionErrors()), observeUpdatePublication); err != nil {
				return err
			}
			if next != nil {
				return next(tx)
			}
			return nil
		default:
			return installation.ErrLayout
		}
	})
	if expected != nil && !authorized && errors.Is(err, installation.ErrLayout) {
		return errors.Join(ErrUpdateUnavailable, err)
	}
	return err
}

func (tx *lockedInstallation) publishInitial(ctx context.Context, policy installation.PreparedPolicy, acquire installation.AcquireRelease, next func(*lockedInstallation) error) error {
	if err := tx.OpenEnrollment(); err != nil {
		return err
	}
	if err := tx.StageEnrollment(ctx, policy, acquire); err != nil {
		return err
	}
	if err := tx.WriteInitialIntent(); err != nil {
		return err
	}
	if err := tx.PublishEnrollment(ctx); err != nil {
		return err
	}
	if next != nil {
		return next(tx)
	}
	return nil
}

// Set only in the isolated crash-test child. Both observations are under lock
// after staging is synced and before the version is published.
var observeUpdatePublication func(intentSynced bool)
