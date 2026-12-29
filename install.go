package skeleupdate

import (
	"context"
	"errors"
)

// ErrRollbackUnavailable indicates that no confirmed active and retained pair
// matches the exact tags supplied to Rollback.
var ErrRollbackUnavailable = errors.New("skeleupdate: rollback unavailable")

// InstallConfig defines the consumer's installation layout and pinned release
// policy. Supply the same policy for Install, Update, EnrollLocal,
// Recover and Rollback, including for retained versions. Never derive it from release metadata,
// local distribution materials or the installation record.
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
// Install, EnrollLocal, Recover and Rollback require macOS ARM64 with cgo,
// an ordinary user and trusted, stable paths on one writable local APFS
// volume with ownership enabled. Other targets return errors.ErrUnsupported.
func Install(ctx context.Context, cfg InstallConfig, tag string) error {
	return install(ctx, cfg, nil, tag)
}

// ErrActiveChanged indicates that the verified active tag differs from the
// exact source approved for Update.
var ErrActiveChanged = errors.New("skeleupdate: active tag changed")

// ErrUpdateUnavailable indicates that Update found no eligible confirmed
// installation. Inspect the layout before deciding how to proceed.
var ErrUpdateUnavailable = errors.New("skeleupdate: update unavailable")

// Update authenticates and activates only targetTag, a strictly newer stable
// release, retaining the previously active version for Rollback. Under the
// installation lock it verifies the installation and requires the original
// spelling of expectedActiveTag before downloading or staging the target.
// A mismatch returns ErrActiveChanged without changing the installation.
// Tag equality does not detect intervening changes back to the same tag (ABA).
//
// Update never enrolls, recovers or executes the product. As with Install,
// inspect after errors: publication or activation may already be visible.
// See Install for platform and filesystem requirements.
func Update(ctx context.Context, cfg InstallConfig, expectedActiveTag, targetTag string) error {
	return install(ctx, cfg, &expectedActiveTag, targetTag)
}

// EnrollLocal authenticates and installs the exact stable tag from directory.
// The directory path must be clean. It must contain the selected distribution archive, SHA256SUMS
// and SHA256SUMS.minisig. Trust comes only from cfg, not from directory.
// EnrollLocal never downloads, executes, updates, adopts or recovers.
// It requires an absent installation and the same platform and managed
// filesystem as Install. On error, inspect the layout before retrying.
func EnrollLocal(ctx context.Context, cfg InstallConfig, tag, directory string) error {
	return enrollLocal(ctx, cfg, tag, directory)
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

// Rollback switches from the confirmed active tag to the retained previous
// tag. The caller must explicitly approve that exact pair. Under lock,
// Rollback checks fromTag and toTag against the original spellings of the
// confirmed and retained tags, respectively. If there is no matching pair,
// it returns an error matching ErrRollbackUnavailable.
//
// Rollback reauthorizes both versions offline with cfg and swaps their roles,
// preserving both versions and their evidence. To switch back, explicitly
// approve a new Rollback with the reversed tags. Rollback never downloads,
// executes or migrates data. On error, use InspectInstallation before deciding
// what to do next; the switch may already be visible. Only Recover reconciles
// a pending rollback. See Install for platform and filesystem requirements.
func Rollback(ctx context.Context, cfg InstallConfig, fromTag, toTag string) error {
	return rollback(ctx, cfg, fromTag, toTag)
}
