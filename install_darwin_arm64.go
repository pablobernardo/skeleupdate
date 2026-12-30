//go:build cgo && !ios

package skeleupdate

import (
	"context"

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
	return withInstallationPublication(ctx, cfg.InspectConfig, policy, expected, nil, func(tx *lockedInstallation) error {
		return tx.activate(ctx, policy, false)
	})
}

func recoverInstallation(ctx context.Context, cfg InstallConfig) error {
	policy := cfg.preparedPolicy()
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx *lockedInstallation) error {
		return tx.activate(ctx, policy, true)
	})
}

func (cfg InstallConfig) preparedPolicy() installation.PreparedPolicy {
	return installation.PreparedPolicy{
		Product: cfg.Product, Executable: cfg.Executable, AssetName: cfg.AssetName, Notices: cfg.Notices,
		Owner: cfg.Owner, Repository: cfg.Repository, ReleaseProduct: cfg.Product, PublicKey: cfg.PublicKey, MaxBytes: cfg.MaxBytes,
	}
}
