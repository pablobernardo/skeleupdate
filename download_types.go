package skeleupdate

import "errors"

// DownloadConfig identifies an exact stable release and one uploaded artifact.
type DownloadConfig struct {
	Owner      string
	Repository string
	Tag        string
	AssetName  string
	MaxBytes   int64 // Zero defaults to 128 MiB; negative values are invalid.
}

// DownloadedArtifact describes a verified temporary file owned by the caller.
type DownloadedArtifact struct {
	Path   string
	Size   int64
	SHA256 string // Lowercase hexadecimal.
}

var (
	// ErrReleaseNotFound indicates that GitHub could not find the requested release.
	ErrReleaseNotFound = errors.New("skeleupdate: release not found")
	// ErrChecksumNotFound indicates a missing SHA256SUMS asset or matching record.
	ErrChecksumNotFound = errors.New("skeleupdate: checksum not found")
	// ErrInvalidChecksum indicates a malformed SHA256SUMS record.
	ErrInvalidChecksum = errors.New("skeleupdate: invalid checksum record")
	// ErrAmbiguousChecksum indicates multiple uploaded checksum assets or duplicate records.
	ErrAmbiguousChecksum = errors.New("skeleupdate: ambiguous checksum")
	// ErrChecksumMismatch indicates that the artifact does not match the listed digest.
	ErrChecksumMismatch = errors.New("skeleupdate: checksum mismatch")
	// ErrIncompleteDownload indicates a truncated download response.
	ErrIncompleteDownload = errors.New("skeleupdate: incomplete download")
	// ErrDownloadTooLarge indicates that a body exceeds its declared size or configured limit.
	ErrDownloadTooLarge = errors.New("skeleupdate: download exceeds size limit")
)
