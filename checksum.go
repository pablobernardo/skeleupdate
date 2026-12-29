package skeleupdate

import (
	"crypto/sha256"
	"fmt"

	"github.com/pablobernardo/skeleupdate/internal/release"
)

func parseChecksums(text, assetName string) ([sha256.Size]byte, error) {
	digest, problem, line := release.ParseChecksums(text, assetName)
	// Read public sentinels only when their failure is reported.
	switch problem {
	case release.ChecksumInvalid:
		return digest, fmt.Errorf("%w at line %d", ErrInvalidChecksum, line)
	case release.ChecksumDuplicate:
		return digest, fmt.Errorf("%w at line %d", ErrAmbiguousChecksum, line)
	case release.ChecksumMissing:
		return digest, ErrChecksumNotFound
	}
	return digest, nil
}
