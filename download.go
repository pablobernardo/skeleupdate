package skeleupdate

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"runtime"

	acquisition "github.com/pablobernardo/skeleupdate/internal/download"
)

// Download fetches the exact stable tag and verifies the uploaded artifact
// against SHA256SUMS from the same release. It does not authenticate the publisher.
// A two-minute deadline covers the operation, shortened by ctx. On success the
// caller owns the temporary file and must remove it when finished. On error
// Download returns a zero DownloadedArtifact. Download clones http.DefaultTransport
// (which must be a non-nil *http.Transport) and uses HTTP/1 without connection
// reuse to prevent automatic retries. On Windows it returns errors.ErrUnsupported
// wrapped with an explanation before any network or file access.
//
// The deadline cannot interrupt blocked filesystem calls.
func Download(ctx context.Context, cfg DownloadConfig) (DownloadedArtifact, error) {
	if runtime.GOOS == "windows" {
		return DownloadedArtifact{}, fmt.Errorf("skeleupdate: Download on Windows cannot guarantee private temporary files: %w", errors.ErrUnsupported)
	}
	return download(ctx, cfg, nil, "")
}

func download(ctx context.Context, cfg DownloadConfig, transport http.RoundTripper, tempDir string) (DownloadedArtifact, error) {
	file, err := acquisition.Fetch(ctx, cfg.Owner, cfg.Repository, cfg.Tag, cfg.AssetName, cfg.MaxBytes, transport, tempDir, nil, acquisitionErrors())
	return DownloadedArtifact(file), err
}

func acquisitionErrors() acquisition.Errors {
	return acquisition.Errors{
		InvalidConfig:      &ErrInvalidConfig,
		RateLimited:        &ErrRateLimited,
		ReleaseNotFound:    &ErrReleaseNotFound,
		AssetNotFound:      &ErrAssetNotFound,
		AmbiguousAsset:     &ErrAmbiguousAsset,
		ChecksumNotFound:   &ErrChecksumNotFound,
		InvalidChecksum:    &ErrInvalidChecksum,
		AmbiguousChecksum:  &ErrAmbiguousChecksum,
		ChecksumMismatch:   &ErrChecksumMismatch,
		IncompleteDownload: &ErrIncompleteDownload,
		DownloadTooLarge:   &ErrDownloadTooLarge,
		Authentication:     &ErrAuthentication,
	}
}

func parseChecksums(text, assetName string) ([sha256.Size]byte, error) {
	return acquisition.ParseChecksums(text, assetName, acquisitionErrors())
}
