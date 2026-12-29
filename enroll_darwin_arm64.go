//go:build cgo && !ios

package skeleupdate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pablobernardo/skeleupdate/internal/authenticity"
	"github.com/pablobernardo/skeleupdate/internal/github"
)

func enrollLocal(ctx context.Context, cfg InstallConfig, tag, directory string) error {
	if err := checkEvidenceSupport(ctx); err != nil {
		return err
	}
	if cfg.AssetName == nil || directory != filepath.Clean(directory) {
		return ErrInvalidConfig
	}
	policy := cfg.preparedPolicy().forInstallationTag(tag)
	if _, err := policy.archiveLimit(); err != nil {
		return err
	}
	if _, err := policy.payloadNames(); err != nil {
		return err
	}
	return withLockedInstallation(ctx, cfg.InspectConfig, func(tx *lockedInstallation) error {
		if tx.home != nil {
			return fmt.Errorf("skeleupdate: local enrollment requires an absent home: %w", os.ErrExist)
		}
		if err := requireInstallationVacancy(tx.launcherParent, filepath.Base(cfg.Launcher)); err != nil {
			return err
		}
		return tx.publishInitial(ctx, policy, localInstallationRelease(directory), func(tx *lockedInstallation) error {
			return tx.activate(ctx, policy, false)
		})
	})
}

// Pin the source directory once. Only verified bytes cross into the private
// workspace; extraction and evidence retention never reopen the source.
func localInstallationRelease(directory string) acquireInstallationRelease {
	return func(ctx context.Context, release AuthenticatedDownloadConfig, workspace string) (_ AuthenticatedArtifact, _ signedReleaseManifest, err error) {
		var artifact AuthenticatedArtifact
		var proof signedReleaseManifest
		source, err := os.OpenFile(directory, preparationDirFlags, 0)
		if err != nil {
			return artifact, proof, err
		}
		defer func() { err = errors.Join(err, source.Close()) }()
		manifest, err := readLocalMaterial(ctx, source, preparedManifest, github.MaxChecksumBytes)
		if err != nil {
			return artifact, proof, err
		}
		signature, err := readLocalMaterial(ctx, source, preparedSignature, authenticity.MaxSignatureBytes)
		if err != nil {
			return artifact, proof, err
		}
		if err := release.verifyReleaseManifest(manifest, signature); err != nil {
			return artifact, proof, err
		}
		digest, err := parseChecksums(string(manifest), release.AssetName)
		if err != nil {
			return artifact, proof, err
		}
		archive, err := readLocalMaterial(ctx, source, release.AssetName, release.MaxBytes)
		if err != nil {
			return artifact, proof, err
		}
		if sha256.Sum256(archive) != digest {
			return artifact, proof, ErrChecksumMismatch
		}
		if err := ctx.Err(); err != nil {
			return artifact, proof, err
		}
		file, err := os.CreateTemp(workspace, "skeleupdate-*")
		if err != nil {
			return artifact, proof, err
		}
		defer func() { err = errors.Join(err, file.Close()) }()
		if _, err := file.Write(archive); err != nil {
			return artifact, proof, err
		}
		return AuthenticatedArtifact{file: DownloadedArtifact{
			Path: file.Name(), Size: int64(len(archive)), SHA256: fmt.Sprintf("%x", digest),
		}}, signedReleaseManifest{manifest: string(manifest), signature: string(signature)}, nil
	}
}

func readLocalMaterial(ctx context.Context, dir *os.File, name string, limit int64) (_ []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, info, err := openPreparationEntry(dir, name, 0)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return readSizedPreparation(ctx, f, info.Size(), limit)
}
