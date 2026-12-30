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
			if !installationTag(version) || semver.Prerelease(release.FullVersion(version)) != "" {
				return ErrInvalidVersion
			}
		}
	}
	policy := cfg.preparedPolicy().forInstallationTag(tag)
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

func (cfg InstallConfig) preparedPolicy() preparedVersionPolicy {
	return preparedVersionPolicy{
		product: cfg.Product, executable: cfg.Executable, assetName: cfg.AssetName, notices: cfg.Notices,
		release: AuthenticatedDownloadConfig{
			Product:   cfg.Product,
			PublicKey: cfg.PublicKey,
			DownloadConfig: DownloadConfig{
				Owner: cfg.Owner, Repository: cfg.Repository, MaxBytes: cfg.MaxBytes,
			},
		},
	}
}
