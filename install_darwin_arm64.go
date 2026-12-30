//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"path/filepath"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

func install(ctx context.Context, cfg InstallConfig, expected *string, tag string) error {
	if err := installation.CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	if cfg.AssetName == nil {
		return ErrInvalidConfig
	}
	if expected != nil {
		for _, version := range []string{*expected, tag} {
			if !installation.InstallationTag(version) || semver.Prerelease(release.FullVersion(version)) != "" {
				return ErrInvalidVersion
			}
		}
	}
	policy := cfg.preparedPolicy().ForInstallationTag(tag)
	return withInstallationPublication(ctx, cfg.InspectConfig, policy, expected, nil, func(tx installation.Transaction) error {
		return tx.Activate(ctx, policy, false)
	})
}

func enrollLocal(ctx context.Context, cfg InstallConfig, tag, directory string) error {
	if err := installation.CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	if cfg.AssetName == nil || directory != filepath.Clean(directory) {
		return ErrInvalidConfig
	}
	policy := cfg.preparedPolicy().ForInstallationTag(tag)
	if _, err := policy.PreparationLimit(acquisitionErrors()); err != nil {
		return err
	}
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx installation.Transaction) error {
		return tx.Enroll(ctx, policy, installation.LocalRelease(directory, acquisitionErrors()))
	})
}

func recoverInstallation(ctx context.Context, cfg InstallConfig) error {
	policy := cfg.preparedPolicy()
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx installation.Transaction) error {
		return tx.Activate(ctx, policy, true)
	})
}

// Set only in the isolated crash-test child. Both observations are under lock
// after rollback intent is synced and before it is confirmed.
var observeRollback func(currentSwitched bool)

func rollback(ctx context.Context, cfg InstallConfig, fromTag, toTag string) error {
	policy := cfg.preparedPolicy()
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx installation.Transaction) error {
		return tx.Rollback(ctx, policy, fromTag, toTag, ErrRollbackUnavailable, observeRollback)
	})
}

func (cfg InstallConfig) preparedPolicy() installation.PreparedPolicy {
	return installation.PreparedPolicy{
		Product: cfg.Product, Executable: cfg.Executable, AssetName: cfg.AssetName, Notices: cfg.Notices,
		Owner: cfg.Owner, Repository: cfg.Repository, ReleaseProduct: cfg.Product, PublicKey: cfg.PublicKey, MaxBytes: cfg.MaxBytes,
	}
}
