package skeleupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"

	acquisition "github.com/pablobernardo/skeleupdate/internal/download"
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
	return downloadAuthenticatedManifest(ctx, cfg, nil, "", nil)
}

// Only installation preparation asks for the bytes needed for offline
// authorization. The public artifact remains a comparable file description.
type signedReleaseManifest struct{ manifest, signature string }

func downloadAuthenticatedManifest(ctx context.Context, cfg AuthenticatedDownloadConfig, transport http.RoundTripper, dir string, proof *signedReleaseManifest) (AuthenticatedArtifact, error) {
	trust := acquisition.Trust{Product: cfg.Product, PublicKey: cfg.PublicKey}
	if proof != nil {
		trust.KeepEvidence = func(manifest, signature string) {
			*proof = signedReleaseManifest{manifest: manifest, signature: signature}
		}
	}
	file, err := acquisition.Fetch(ctx, cfg.Owner, cfg.Repository, cfg.Tag, cfg.AssetName, cfg.MaxBytes, transport, dir, &trust, acquisitionErrors())
	if err != nil {
		return AuthenticatedArtifact{}, err
	}
	return AuthenticatedArtifact{file: DownloadedArtifact(file)}, nil
}

func (trust AuthenticatedDownloadConfig) verifyReleaseManifest(manifest, signature []byte) error {
	return acquisition.VerifyManifest(trust.PublicKey, manifest, signature, trust.Owner, trust.Repository, trust.Product, trust.Tag, &ErrAuthentication)
}
