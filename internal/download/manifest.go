package download

import (
	"bytes"
	"context"
	"fmt"

	"github.com/pablobernardo/skeleupdate/internal/authenticity"
	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
)

// Trust binds a signed manifest to the configured product and pinned key.
// KeepEvidence, when set by installation preparation, receives the original
// bytes after authentication and before checksum parsing or artifact transfer.
type Trust struct {
	Product, PublicKey string
	KeepEvidence       func(manifest, signature string)
}

func lookupManifest(ctx context.Context, client *github.AssetClient, owner, repo, tag, name string, trust *Trust, errs Errors) (github.ReleaseAsset, []byte, error) {
	var assets github.ReleaseAssets
	var signature []byte
	var err error
	if trust == nil {
		assets, err = client.Lookup(ctx, owner, repo, tag, name)
	} else {
		if !release.ValidSegment(trust.Product) || trust.PublicKey == "" {
			return github.ReleaseAsset{}, nil, *errs.InvalidConfig
		}
		assets, signature, err = client.LookupSigned(ctx, owner, repo, tag, name)
	}
	if err != nil {
		return github.ReleaseAsset{}, nil, errs.classify(err)
	}
	var sums bytes.Buffer
	if _, err := client.Copy(ctx, owner, repo, assets.Checksums, &sums, release.MaxChecksumBytes); err != nil {
		return github.ReleaseAsset{}, nil, fmt.Errorf("read SHA256SUMS: %w", errs.classify(err))
	}
	manifest := sums.Bytes()
	if trust != nil {
		if err := VerifyManifest(trust.PublicKey, manifest, signature, owner, repo, trust.Product, tag, errs.Authentication); err != nil {
			return github.ReleaseAsset{}, nil, err
		}
		if trust.KeepEvidence != nil {
			trust.KeepEvidence(string(manifest), string(signature))
		}
	}
	return assets.Artifact, manifest, nil
}

// VerifyManifest checks the exact release identity for both online acquisition
// and offline verification of installation evidence.
func VerifyManifest(key string, manifest, signature []byte, owner, repo, product, tag string, authentication *error) error {
	if !authenticity.Verify(key, manifest, signature, owner, repo, product, tag) {
		return *authentication
	}
	return nil
}
