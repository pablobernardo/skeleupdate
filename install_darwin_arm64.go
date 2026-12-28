//go:build cgo && !ios

package skeleupdate

import "context"

func install(ctx context.Context, cfg InstallConfig, tag string) error {
	if err := checkEvidenceSupport(ctx); err != nil {
		return err
	}
	if cfg.AssetName == nil {
		return ErrInvalidConfig
	}
	policy := cfg.preparedPolicy().forInstallationTag(tag)
	return withInstallationPublication(ctx, cfg.InspectConfig, policy, nil, func(tx *lockedInstallation) error {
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
