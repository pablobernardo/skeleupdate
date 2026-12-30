package skeleupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pablobernardo/skeleupdate/internal/archive"
	"github.com/pablobernardo/skeleupdate/internal/authenticity"
	acquisition "github.com/pablobernardo/skeleupdate/internal/download"
	installation "github.com/pablobernardo/skeleupdate/internal/install"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
	"golang.org/x/sys/unix"
)

const (
	preparedEvidenceDir = ".skeleupdate-evidence"
	preparedManifest    = "SHA256SUMS"
	preparedSignature   = "SHA256SUMS.minisig"
	preparedArchive     = "archive.tar.gz"
)

// The caller supplies policy independently for the exact tag being checked.
// A record may select a tag; it cannot supply the product, key, platform naming
// convention, repository, executable or notice policy.
type preparedVersionPolicy struct {
	product, executable string
	release             AuthenticatedDownloadConfig
	assetName           func(tag, platform string) string
	notices             []string
}

func (p preparedVersionPolicy) archiveLimit() (int64, error) {
	r := p.release
	if p.assetName == nil || !release.ValidSegment(p.product) || r.Product != p.product || r.PublicKey == "" ||
		!release.ValidSegment(r.Owner) || !release.ValidSegment(r.Repository) || !installationTag(r.Tag) ||
		semver.Prerelease(release.FullVersion(r.Tag)) != "" || r.MaxBytes < 0 || !release.ValidAssetBasename(r.AssetName) ||
		r.AssetName == preparedManifest || r.AssetName == preparedSignature || r.AssetName != p.assetName(r.Tag, "darwin_arm64") {
		return 0, ErrInvalidConfig
	}
	if r.MaxBytes == 0 {
		return archive.MaxCompressedBytes, nil
	}
	return min(r.MaxBytes, archive.MaxCompressedBytes), nil
}

func (p preparedVersionPolicy) payloadNames() (map[string]bool, error) {
	names, err := installation.PreparedPayloadNames(p.executable, p.notices, acquisitionErrors())
	for name := range names {
		if strings.EqualFold(name, preparedEvidenceDir) {
			return nil, ErrInvalidConfig
		}
	}
	return names, err
}

// acquireInstallationRelease returns the authenticated archive and its signed
// manifest for the supplied release policy, including the bounded MaxBytes.
// The workspace is caller-owned and is the only place to create scratch files.
type acquireInstallationRelease func(ctx context.Context, release AuthenticatedDownloadConfig, workspace string) (AuthenticatedArtifact, signedReleaseManifest, error)

func remoteInstallationRelease(transport http.RoundTripper) acquireInstallationRelease {
	return func(ctx context.Context, release AuthenticatedDownloadConfig, workspace string) (AuthenticatedArtifact, signedReleaseManifest, error) {
		var proof signedReleaseManifest
		archive, err := downloadAuthenticatedManifest(ctx, release, transport, workspace, &proof)
		return archive, proof, err
	}
}

// prepareInstallationVersion stages one unpublished version under an empty,
// caller-owned private workspace. The caller supplies trusted, stable ancestors,
// exclusion, and cleanup of the entire workspace on every outcome. No record,
// launcher or published version is consulted or changed here.
func prepareInstallationVersion(ctx context.Context, workspace string, policy preparedVersionPolicy, acquire acquireInstallationRelease) (_ string, err error) {
	if err := installation.CheckEvidenceSupport(ctx); err != nil {
		return "", err
	}
	limit, err := policy.archiveLimit()
	if err != nil {
		return "", err
	}
	if _, err := policy.payloadNames(); err != nil {
		return "", err
	}
	parent, err := os.OpenFile(workspace, installation.PreparationDirFlags, 0)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	info, err := parent.Stat()
	if err != nil {
		return "", err
	}
	device := installation.PreparationDevice(info)
	if err := installation.CheckPreparationEntry(parent, info, os.ModeDir, 0700, device); err != nil {
		return "", err
	}
	if info.Mode().Perm() != 0700 {
		return "", os.ErrPermission
	}
	release := policy.release
	release.MaxBytes = limit
	archive, proof, err := acquire(ctx, release, workspace)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path := filepath.Join(workspace, release.Tag)
	if err := os.Mkdir(path, 0700); err != nil {
		return "", err
	}
	snapshot, err := installation.ExtractPreparedSnapshot(ctx, acquisition.Artifact(archive.Artifact()), path, policy.executable, policy.notices, acquisitionErrors())
	if err != nil {
		return "", err
	}
	if err := storePreparedEvidence(ctx, parent, release.Tag, proof, snapshot, device); err != nil {
		return "", err
	}
	// Verify the actual private tree that would be handed off, using the same
	// read-only boundary later callers use before operating on a retained tree.
	if err := reauthorizePreparedVersion(ctx, parent, policy); err != nil {
		return "", err
	}
	return path, nil
}

func storePreparedEvidence(ctx context.Context, parent *os.File, tag string, proof signedReleaseManifest, snapshot []byte, device int32) (err error) {
	version, _, err := installation.OpenPreparedEntry(parent, tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	if err := unix.Mkdirat(int(version.Fd()), preparedEvidenceDir, 0700); err != nil {
		return err
	}
	dir, _, err := installation.OpenPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	for _, file := range []archive.File{
		{Name: preparedManifest, Data: []byte(proof.manifest), Mode: 0600},
		{Name: preparedSignature, Data: []byte(proof.signature), Mode: 0600},
		{Name: preparedArchive, Data: snapshot, Mode: 0600},
	} {
		if err := installation.WritePreparedFile(ctx, int(dir.Fd()), file); err != nil {
			return fmt.Errorf("retain %q: %w", file.Name, err)
		}
	}
	return nil
}

// reauthorizePreparedVersion reads only parent/<policy.release.Tag>. The caller
// supplies the already opened workspace or versions directory on the intended
// managed volume, with trusted ancestors and exclusion held through subsequent
// use. This verifies contents, not freshness or permission to publish/activate.
func reauthorizePreparedVersion(ctx context.Context, parent *os.File, policy preparedVersionPolicy) (err error) {
	if err := installation.CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	limit, err := policy.archiveLimit()
	if err != nil {
		return err
	}
	expected, err := policy.payloadNames()
	if err != nil {
		return err
	}
	info, err := parent.Stat()
	if err != nil {
		return err
	}
	device := installation.PreparationDevice(info)
	if err := installation.CheckPreparationEntry(parent, info, os.ModeDir, 0500, device); err != nil {
		return err
	}
	version, _, err := installation.OpenPreparedEntry(parent, policy.release.Tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	if err := installation.ExactPreparedEntries(version, append([]string{preparedEvidenceDir, policy.executable}, policy.notices...)...); err != nil {
		return err
	}
	dir, _, err := installation.OpenPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if err := installation.ExactPreparedEntries(dir, preparedManifest, preparedSignature, preparedArchive); err != nil {
		return err
	}
	manifest, err := installation.ReadPreparedEntry(ctx, dir, preparedManifest, 0600, release.MaxChecksumBytes, device, acquisitionErrors())
	if err != nil {
		return err
	}
	signature, err := installation.ReadPreparedEntry(ctx, dir, preparedSignature, 0600, authenticity.MaxSignatureBytes, device, acquisitionErrors())
	if err != nil {
		return err
	}
	if err := policy.release.verifyReleaseManifest(manifest, signature); err != nil {
		return err
	}
	digest, err := parseChecksums(string(manifest), policy.release.AssetName)
	if err != nil {
		return err
	}
	archive, err := installation.ReadPreparedEntry(ctx, dir, preparedArchive, 0600, limit, device, acquisitionErrors())
	if err != nil {
		return err
	}
	if sha256.Sum256(archive) != digest {
		return ErrChecksumMismatch
	}
	files, err := installation.ReadPreparedArchive(ctx, archive, expected, acquisitionErrors())
	if err != nil {
		return fmt.Errorf("read retained preparation archive: %w", err)
	}
	for _, file := range files {
		got, err := installation.ReadPreparedEntry(ctx, version, file.Name, file.Mode, int64(len(file.Data)), device, acquisitionErrors())
		if err != nil {
			return err
		}
		if !bytes.Equal(got, file.Data) {
			return fmt.Errorf("verify prepared %q: %w", file.Name, ErrChecksumMismatch)
		}
		if file.Name == policy.executable {
			if err := installation.ValidatePreparedMachO(ctx, bytes.NewReader(got), int64(len(got))); err != nil {
				return fmt.Errorf("validate prepared executable: %w", err)
			}
		}
	}
	return ctx.Err()
}
