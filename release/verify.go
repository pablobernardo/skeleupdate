package release

import (
	"errors"
	"fmt"

	"github.com/pablobernardo/skeleupdate/internal/authenticity"
)

// MaxSignatureBytes is the maximum size in bytes of a detached Minisign
// signature, including both comments. Callers can use it to bound input reads.
const MaxSignatureBytes = authenticity.MaxSignatureBytes

// VerifyManifest authenticates the original SHA256SUMS bytes and returns the
// artifacts in declaration order. The caller must independently pin publicKey
// (a canonical base64 Minisign Ed25519 public key) and supply the expected
// release identity. Only modern, prehashed Minisign signatures are accepted;
// the authenticated trusted comment must match TrustedComment(expected) exactly.
//
// VerifyManifest checks the size limits and expected identity before
// authenticating, and validates manifest syntax only after authentication.
// It does not modify the inputs or check the contents of any artifact.
// On error it returns no artifacts.
func VerifyManifest(manifest, signature []byte, publicKey string, expected Identity) ([]Artifact, error) {
	if len(manifest) > MaxManifestBytes {
		return nil, fmt.Errorf("release: manifest exceeds %d bytes", MaxManifestBytes)
	}
	if len(signature) > MaxSignatureBytes {
		return nil, fmt.Errorf("release: signature exceeds %d bytes", MaxSignatureBytes)
	}
	if _, err := TrustedComment(expected); err != nil {
		return nil, err
	}
	if !authenticity.Verify(publicKey, manifest, signature, expected.Owner, expected.Repository, expected.Product, expected.Tag) {
		return nil, errors.New("release: manifest authentication failed")
	}
	return ParseManifest(manifest)
}
