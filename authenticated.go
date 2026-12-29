package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime"

	"github.com/pablobernardo/skeleupdate/internal/authenticity"
	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
)

// ErrAuthentication indicates an invalid signature or unexpected release identity.
var ErrAuthentication = errors.New("skeleupdate: manifest authentication failed")

// AuthenticatedDownloadConfig binds a release to independently configured trust.
// Never obtain PublicKey or Product from the release being checked.
type AuthenticatedDownloadConfig struct {
	DownloadConfig
	Product   string // ASCII letters, digits, hyphen, underscore or dot; not . or ..
	PublicKey string // Canonical base64 line of the product's Minisign Ed25519 public key.
}

// AuthenticatedArtifact records a successful authenticated download. Its zero
// value is invalid. It does not attest to the current contents of a mutable path.
type AuthenticatedArtifact struct {
	file DownloadedArtifact
}

// Artifact returns a copy of the temporary file description for use and cleanup.
func (a AuthenticatedArtifact) Artifact() DownloadedArtifact { return a.file }

// DownloadAuthenticated requires SHA256SUMS.minisig and the exact trusted comment
// "skeleupdate-v1 github.com/OWNER/REPOSITORY PRODUCT TAG". It never falls back
// to Download. The same deadline, platform restrictions and caller cleanup apply.
// Success does not establish freshness, safety or permission to install.
func DownloadAuthenticated(ctx context.Context, cfg AuthenticatedDownloadConfig) (AuthenticatedArtifact, error) {
	if runtime.GOOS == "windows" {
		return AuthenticatedArtifact{}, fmt.Errorf("skeleupdate: DownloadAuthenticated on Windows cannot guarantee private temporary files: %w", errors.ErrUnsupported)
	}
	return downloadAuthenticated(ctx, cfg, nil, "")
}

func downloadAuthenticated(ctx context.Context, cfg AuthenticatedDownloadConfig, transport http.RoundTripper, dir string) (AuthenticatedArtifact, error) {
	return downloadAuthenticatedManifest(ctx, cfg, transport, dir, nil)
}

// Only installation preparation asks for the bytes needed for offline
// authorization. The public artifact remains a comparable file description.
type signedReleaseManifest struct{ manifest, signature string }

func downloadAuthenticatedManifest(ctx context.Context, cfg AuthenticatedDownloadConfig, transport http.RoundTripper, dir string, proof *signedReleaseManifest) (AuthenticatedArtifact, error) {
	trust := cfg
	file, err := downloadWithTempSetup(ctx, cfg.DownloadConfig,
		func(ctx context.Context, client *github.AssetClient, cfg DownloadConfig) (github.ReleaseAsset, []byte, error) {
			return trust.lookupAuthenticated(ctx, client, cfg, proof)
		}, transport, func() (string, error) { return protectedTempDir(dir) }, os.CreateTemp)
	if err != nil {
		return AuthenticatedArtifact{}, err
	}
	return AuthenticatedArtifact{file: file}, nil
}

func (trust AuthenticatedDownloadConfig) lookupAuthenticated(ctx context.Context, client *github.AssetClient, cfg DownloadConfig, proof *signedReleaseManifest) (github.ReleaseAsset, []byte, error) {
	if !release.ValidSegment(trust.Product) || trust.PublicKey == "" {
		return github.ReleaseAsset{}, nil, ErrInvalidConfig
	}
	assets, signature, err := client.LookupSigned(ctx, cfg.Owner, cfg.Repository, cfg.Tag, cfg.AssetName)
	if err != nil {
		return github.ReleaseAsset{}, nil, downloadError(err)
	}
	artifact, manifest, err := readManifest(ctx, client, cfg, assets)
	if err != nil {
		return github.ReleaseAsset{}, nil, err
	}
	if err := trust.verifyReleaseManifest(manifest, signature); err != nil {
		return github.ReleaseAsset{}, nil, err
	}
	if proof != nil {
		*proof = signedReleaseManifest{manifest: string(manifest), signature: string(signature)}
	}
	return artifact, manifest, nil
}

func (trust AuthenticatedDownloadConfig) verifyReleaseManifest(manifest, signature []byte) error {
	comment, ok := authenticity.Verify(trust.PublicKey, manifest, signature)
	want := "skeleupdate-v1 github.com/" + trust.Owner + "/" + trust.Repository + " " + trust.Product + " " + trust.Tag
	if !ok || comment != want {
		return ErrAuthentication
	}
	return nil
}
