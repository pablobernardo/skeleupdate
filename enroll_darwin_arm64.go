//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"path/filepath"

	installation "github.com/pablobernardo/skeleupdate/internal/install"
)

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
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx *lockedInstallation) error {
		if err := tx.RequireAbsentHome(); err != nil {
			return err
		}
		return tx.publishInitial(ctx, policy, installation.LocalRelease(directory, acquisitionErrors()), func(tx *lockedInstallation) error {
			return tx.activate(ctx, policy, false)
		})
	})
}
