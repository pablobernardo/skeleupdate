package download

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
)

// Errors binds acquisition failures to the root's public error variables.
// Each binding is read at the point of failure, except RateLimited, which
// is captured by the GitHub client at its creation.
type Errors struct {
	InvalidConfig, RateLimited, ReleaseNotFound                            *error
	AssetNotFound, AmbiguousAsset                                          *error
	ChecksumNotFound, InvalidChecksum, AmbiguousChecksum, ChecksumMismatch *error
	IncompleteDownload, DownloadTooLarge, Authentication                   *error
}

// ParseChecksums is shared with offline verification of installation evidence.
func ParseChecksums(text, assetName string, errs Errors) ([sha256.Size]byte, error) {
	digest, problem, line := release.ParseChecksums(text, assetName)
	switch problem {
	case release.ChecksumInvalid:
		return digest, fmt.Errorf("%w at line %d", *errs.InvalidChecksum, line)
	case release.ChecksumDuplicate:
		return digest, fmt.Errorf("%w at line %d", *errs.AmbiguousChecksum, line)
	case release.ChecksumMissing:
		return digest, *errs.ChecksumNotFound
	}
	return digest, nil
}

func (errs Errors) classify(err error) error {
	var identity error
	switch {
	case errors.Is(err, github.ErrInvalidConfig):
		identity = *errs.InvalidConfig
	case errors.Is(err, github.ErrReleaseNotFound):
		identity = *errs.ReleaseNotFound
	case errors.Is(err, github.ErrChecksumAssetNotFound):
		return fmt.Errorf("%w: %w: %w", *errs.ChecksumNotFound, *errs.AssetNotFound, err)
	case errors.Is(err, github.ErrAmbiguousChecksumAsset):
		return fmt.Errorf("%w: %w: %w", *errs.AmbiguousChecksum, *errs.AmbiguousAsset, err)
	case errors.Is(err, github.ErrAssetNotFound):
		identity = *errs.AssetNotFound
	case errors.Is(err, github.ErrAmbiguousAsset):
		identity = *errs.AmbiguousAsset
	case errors.Is(err, github.ErrAssetTooLarge):
		identity = *errs.DownloadTooLarge
	case errors.Is(err, io.ErrUnexpectedEOF):
		identity = *errs.IncompleteDownload
	default:
		return err
	}
	return fmt.Errorf("%w: %w", identity, err)
}
