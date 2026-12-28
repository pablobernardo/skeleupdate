package skeleupdate

import (
	"context"
	"errors"
)

// ErrRollbackUnavailable indicates that no confirmed pair matches the requested rollback.
var ErrRollbackUnavailable = errors.New("skeleupdate: rollback unavailable")

// InstallConfig defines the consumer's installation layout and pinned release
// policy. Supply the same policy for Install and Recover, including for any
// retained version. Never derive it from release metadata or the local record.
type InstallConfig struct {
	InspectConfig
	Owner      string
	Repository string
	PublicKey  string // Canonical base64 line of the product's Minisign Ed25519 public key.

	// AssetName returns the exact uploaded basename for the original tag and
	// platform ("darwin_arm64"). It is trusted consumer code: it must be pure,
	// deterministic and offline, and may be called repeatedly, for old tags too.
	AssetName func(tag, platform string) string
	Notices   []string // Exact additional flat archive basenames, if any.
	MaxBytes  int64    // Compressed archive limit; zero or above 32 MiB uses 32 MiB.
}

// Install authenticates and activates the exact stable tag. It exclusively
// enrolls an absent installation or updates a confirmed one to a strictly
// newer version, retaining the previously active version. It never executes
// the payload. On error, use Inspect to observe the layout before retrying;
// publication or activation may already be visible.
//
// Install and Recover require macOS ARM64 with cgo, an ordinary user and
// trusted, stable paths on one writable local APFS volume with ownership
// enabled. Other build targets return errors.ErrUnsupported.
func Install(ctx context.Context, cfg InstallConfig, tag string) error {
	return install(ctx, cfg, tag)
}

// Recover revalidates the installation with cfg and reconciles a recorded
// pending transition. It does not enroll, download, execute, or initiate a
// rollback. It cancels rollback intent if current still selects the confirmed
// version, or confirms the exchange if current already switched. A verified
// confirmed installation is a no-op. On error, use Inspect before retrying;
// reconciliation may already be visible. See Install for platform and
// filesystem requirements.
func Recover(ctx context.Context, cfg InstallConfig) error {
	return recoverInstallation(ctx, cfg)
}
