// Package authenticity verifies detached release manifest signatures and binds them to an expected release.
package authenticity

import "aead.dev/minisign"

// MaxSignatureBytes caps the signature including both comments.
const MaxSignatureBytes = 4096

// Verify checks a modern, prehashed Ed25519 signature, then compares its
// trusted comment to the expected release identity exactly as supplied.
func Verify(key string, manifest, signature []byte, owner, repository, product, tag string) bool {
	var public minisign.PublicKey
	if len(key) != 56 || public.UnmarshalText([]byte(key)) != nil ||
		public.Algorithm() != minisign.EdDSA || public.String() != key {
		return false
	}
	var sig minisign.Signature
	if len(signature) > MaxSignatureBytes || sig.UnmarshalText(signature) != nil ||
		sig.Algorithm != minisign.HashEdDSA || !minisign.Verify(public, manifest, signature) {
		return false
	}
	return sig.TrustedComment == TrustedComment(owner, repository, product, tag)
}

// TrustedComment formats the skeleupdate-v1 comment without validating or
// normalizing any of the supplied fields.
func TrustedComment(owner, repository, product, tag string) string {
	return "skeleupdate-v1 github.com/" + owner + "/" + repository + " " + product + " " + tag
}
