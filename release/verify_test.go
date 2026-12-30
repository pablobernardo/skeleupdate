package release_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"aead.dev/minisign"
	"github.com/pablobernardo/skeleupdate/release"
)

func TestVerifyManifest(t *testing.T) {
	const (
		maxSignature = 4096
		comment      = "skeleupdate-v1 github.com/Example/Tools Demo v1.2.3+Build.7"
		authFailed   = "release: manifest authentication failed"
		invalidTag   = "release: tag must be a full, stable SemVer prefixed with v"
	)
	if release.MaxSignatureBytes != maxSignature {
		t.Errorf("MaxSignatureBytes = %d, want %d", release.MaxSignatureBytes, maxSignature)
	}
	public, private, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := public.String()
	sign := func(manifest, trusted, untrusted string) []byte {
		t.Helper()
		r := minisign.NewReader(strings.NewReader(manifest))
		if _, err := io.Copy(io.Discard, r); err != nil {
			t.Fatal(err)
		}
		return r.SignWithComments(private, trusted, untrusted)
	}

	first := release.Artifact{Name: "z Café.tar.gz", SHA256: sha256.Sum256([]byte("synthetic archive"))}
	second := release.Artifact{Name: "a notice", SHA256: sha256.Sum256([]byte("synthetic notice"))}
	record := fmt.Sprintf("%X  %s", first.SHA256, first.Name)
	// Uppercase hex and no final LF distinguish the signed bytes from a normalized form.
	manifest := record + fmt.Sprintf("\n%x  %s", second.SHA256, second.Name)
	artifacts := []release.Artifact{first, second}
	identity := release.Identity{Owner: "Example", Repository: "Tools", Product: "Demo", Tag: "v1.2.3+Build.7"}
	sig := sign(manifest, comment, "")
	padding := strings.Repeat("x", maxSignature-len(sig)-len("é")) + "é"
	atLimit := sign(manifest, comment, padding)
	overLimit := sign(manifest, comment, padding+"x")
	if len(atLimit) != maxSignature || len(overLimit) != maxSignature+1 {
		t.Fatalf("test signature lengths = %d and %d, want %d and %d", len(atLimit), len(overLimit), maxSignature, maxSignature+1)
	}
	var fullManifest strings.Builder
	var fullArtifacts []release.Artifact
	for i := range 16 {
		name := fmt.Sprintf("%02d", i) + strings.Repeat("x", (4<<10)-66-2-1)
		fullManifest.WriteString(fmt.Sprintf("%x  %s\n", first.SHA256, name))
		fullArtifacts = append(fullArtifacts, release.Artifact{Name: name, SHA256: first.SHA256})
	}
	full := fullManifest.String()
	if len(full) != 64<<10 {
		t.Fatalf("test manifest length = %d, want %d", len(full), 64<<10)
	}
	malformed := record + "\nnot a checksum record"
	legacy := minisign.SignWithComments(private, []byte(manifest), comment, "synthetic legacy signature")

	otherOwner, otherRepo, otherProduct, otherBuild := identity, identity, identity, identity
	otherOwner.Owner = "example"
	otherRepo.Repository = "tools"
	otherProduct.Product = "demo"
	otherBuild.Tag = "v1.2.3+build.7"
	tamperedComment := bytes.Replace(sig, []byte("/Tools Demo "), []byte("/tools Demo "), 1)
	unprefixed, prerelease, invalidProduct := identity, identity, identity
	unprefixed.Tag = "1.2.3+Build.7"
	prerelease.Tag = "v1.2.3-rc.1+Build.7"
	invalidProduct.Product = ".."

	for _, tc := range []struct {
		name      string
		manifest  string
		signature []byte
		key       string
		identity  release.Identity
		want      []release.Artifact
		wantErr   string
	}{
		{"authenticates original bytes and returns exact ordered artifacts", manifest, sig, key, identity, artifacts, ""},
		{"signature at byte limit", manifest, atLimit, key, identity, artifacts, ""},
		{"manifest at byte limit", full, sign(full, comment, ""), key, identity, fullArtifacts, ""},
		{"signature one byte over limit", manifest, overLimit, key, identity, nil, "release: signature exceeds 4096 bytes"},
		{"manifest one byte over limit before authentication", full + "\n", nil, key, identity, nil, "release: manifest exceeds 65536 bytes"},
		{"signature size checked before invalid identity", manifest, overLimit, key, release.Identity{}, nil, "release: signature exceeds 4096 bytes"},
		{"legacy algorithm with otherwise matching signature", manifest, legacy, key, identity, nil, authFailed},
		{"missing proof never falls back to parsing", manifest, nil, key, identity, nil, authFailed},
		{"wrong pinned key", manifest, sig, other.String(), identity, nil, authFailed},
		{"noncanonical pinned key", manifest, sig, key + "\n", identity, nil, authFailed},
		{"tampered manifest with equivalent records", manifest + "\n", sig, key, identity, nil, authFailed},
		{"tampered trusted comment that now matches expected", manifest, tamperedComment, key, otherRepo, nil, authFailed},
		{"authenticated owner differs in case", manifest, sig, key, otherOwner, nil, authFailed},
		{"authenticated repository differs in case", manifest, sig, key, otherRepo, nil, authFailed},
		{"authenticated product differs in case", manifest, sig, key, otherProduct, nil, authFailed},
		{"authenticated build metadata differs in case", manifest, sig, key, otherBuild, nil, authFailed},
		{"missing identity before authentication", manifest, nil, key, release.Identity{}, nil, "release: invalid owner"},
		{"signed matching unprefixed tag is invalid", manifest, sign(manifest, strings.Replace(comment, "v1.2.3", "1.2.3", 1), ""), key, unprefixed, nil, invalidTag},
		{"signed matching prerelease is invalid", manifest, sign(manifest, strings.Replace(comment, "v1.2.3", "v1.2.3-rc.1", 1), ""), key, prerelease, nil, invalidTag},
		{"signed matching invalid product", manifest, sign(manifest, strings.Replace(comment, " Demo ", " .. ", 1), ""), key, invalidProduct, nil, "release: invalid product"},
		{"signed invalid later record returns no partial artifacts", malformed, sign(malformed, comment, ""), key, identity, nil, "release: invalid manifest record at line 2"},
		{"signed empty manifest", "", sign("", comment, ""), key, identity, nil, "release: empty manifest"},
		{"authentication precedes syntax", malformed, sig, key, identity, nil, authFailed},
		{"trusted comment comparison precedes syntax", malformed, sign(malformed, comment, ""), key, otherProduct, nil, authFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, proof := []byte(tc.manifest), bytes.Clone(tc.signature)
			got, err := release.VerifyManifest(in, proof, tc.key, tc.identity)
			if string(in) != tc.manifest || !bytes.Equal(proof, tc.signature) {
				t.Error("VerifyManifest modified its input")
			}
			if tc.wantErr != "" {
				if got != nil || err == nil || err.Error() != tc.wantErr {
					t.Errorf("VerifyManifest returned %d artifacts (nil: %t), error %v; want nil, %q", len(got), got == nil, err, tc.wantErr)
				}
				return
			}
			clear(in)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("VerifyManifest returned %d artifacts, error %v; want %d exact ordered artifacts and nil error", len(got), err, len(tc.want))
			}
		})
	}
}
