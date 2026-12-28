// Package authenticity verifies detached release manifest signatures.
package authenticity

import "aead.dev/minisign"

// MaxSignatureBytes caps the signature including both comments.
const MaxSignatureBytes = 4096

// Verify returns the authenticated trusted comment for a modern, prehashed
// Ed25519 signature. The caller must compare it to the expected release.
func Verify(key string, manifest, signature []byte) (string, bool) {
	var public minisign.PublicKey
	if len(key) != 56 || public.UnmarshalText([]byte(key)) != nil ||
		public.Algorithm() != minisign.EdDSA || public.String() != key {
		return "", false
	}
	var sig minisign.Signature
	if len(signature) > MaxSignatureBytes || sig.UnmarshalText(signature) != nil ||
		sig.Algorithm != minisign.HashEdDSA || !minisign.Verify(public, manifest, signature) {
		return "", false
	}
	return sig.TrustedComment, true
}
