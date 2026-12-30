package release

import (
	"crypto/sha256"
	"errors"
	"fmt"

	internalrelease "github.com/pablobernardo/skeleupdate/internal/release"
)

// MaxManifestBytes is the maximum size in bytes of a SHA256SUMS manifest,
// including record terminators. Callers can use it to bound input reads.
const MaxManifestBytes = internalrelease.MaxChecksumBytes

// Artifact describes an artifact listed in a SHA256SUMS manifest.
type Artifact struct {
	Name   string            // Exact basename from the manifest.
	SHA256 [sha256.Size]byte // Decoded digest of the listed artifact.
}

// ParseManifest validates a nonempty SHA256SUMS manifest and returns its
// artifacts in declaration order. Each record contains 64 hexadecimal digits,
// two spaces, and a printable UTF-8 basename. Records use LF (optional after
// the final record) and are limited to 4 KiB each, excluding the LF.
// Names are case-sensitive and must be unique; SHA256SUMS and
// SHA256SUMS.minisig are reserved. Record errors use one-based line numbers.
// ParseManifest does not modify data, authenticate the manifest, or verify
// artifact contents. On error it returns no artifacts.
func ParseManifest(data []byte) ([]Artifact, error) {
	if len(data) == 0 {
		return nil, errors.New("release: empty manifest")
	}
	if len(data) > MaxManifestBytes {
		return nil, fmt.Errorf("release: manifest exceeds %d bytes", MaxManifestBytes)
	}
	var artifacts []Artifact
	problem, line := internalrelease.VisitManifestRecords(string(data), func(name string, digest [sha256.Size]byte) {
		artifacts = append(artifacts, Artifact{Name: name, SHA256: digest})
	})
	switch problem {
	case internalrelease.ChecksumOK:
		return artifacts, nil
	case internalrelease.ChecksumDuplicate:
		return nil, fmt.Errorf("release: duplicate artifact at line %d", line)
	default:
		return nil, fmt.Errorf("release: invalid manifest record at line %d", line)
	}
}
