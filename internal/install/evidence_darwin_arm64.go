package install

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
	"github.com/pablobernardo/skeleupdate/internal/download"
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

// PreparedPolicy is supplied independently of the installation being checked.
// A record may select an exact tag; it cannot supply trust or payload policy.
type PreparedPolicy struct {
	Product, Executable               string
	Owner, Repository, ReleaseProduct string
	PublicKey, Tag, ArtifactName      string
	MaxBytes                          int64
	AssetName                         func(tag, platform string) string
	Notices                           []string
}

// ForInstallationTag selects the exact tag and computes its platform asset.
// The caller must supply a non-nil AssetName.
func (p PreparedPolicy) ForInstallationTag(tag string) PreparedPolicy {
	p.Tag = tag
	p.ArtifactName = p.AssetName(tag, "darwin_arm64")
	return p
}

// archiveLimit validates release policy and returns the bounded archive limit.
// errs must bind the root sentinel pointers.
func (p PreparedPolicy) archiveLimit(errs download.Errors) (int64, error) {
	if p.AssetName == nil || !release.ValidSegment(p.Product) || p.ReleaseProduct != p.Product || p.PublicKey == "" ||
		!release.ValidSegment(p.Owner) || !release.ValidSegment(p.Repository) || !InstallationTag(p.Tag) ||
		semver.Prerelease(release.FullVersion(p.Tag)) != "" || p.MaxBytes < 0 || !release.ValidAssetBasename(p.ArtifactName) ||
		p.ArtifactName == preparedManifest || p.ArtifactName == preparedSignature || p.ArtifactName != p.AssetName(p.Tag, "darwin_arm64") {
		return 0, *errs.InvalidConfig
	}
	if p.MaxBytes == 0 {
		return archive.MaxCompressedBytes, nil
	}
	return min(p.MaxBytes, archive.MaxCompressedBytes), nil
}

// PreparationLimit validates the release and payload policy and returns the
// bounded archive limit. errs must bind the root sentinel pointers.
func (p PreparedPolicy) PreparationLimit(errs download.Errors) (int64, error) {
	limit, err := p.archiveLimit(errs)
	if err != nil {
		return 0, err
	}
	if _, err := p.payloadNames(errs); err != nil {
		return 0, err
	}
	return limit, nil
}

func (p PreparedPolicy) payloadNames(errs download.Errors) (map[string]bool, error) {
	names, err := preparedPayloadNames(p.Executable, p.Notices, errs)
	for name := range names {
		if strings.EqualFold(name, preparedEvidenceDir) {
			return nil, *errs.InvalidConfig
		}
	}
	return names, err
}

type signedReleaseManifest struct{ manifest, signature string }

// AcquireRelease returns the authenticated archive and signed manifest for the
// supplied policy, including the bounded MaxBytes. Only the caller-owned
// workspace may be used for scratch files.
type AcquireRelease func(ctx context.Context, policy PreparedPolicy, workspace string) (download.Artifact, signedReleaseManifest, error)

// RemoteRelease acquires authenticated release materials from GitHub.
// errs must bind the root sentinel pointers.
func RemoteRelease(transport http.RoundTripper, errs download.Errors) AcquireRelease {
	return func(ctx context.Context, p PreparedPolicy, workspace string) (download.Artifact, signedReleaseManifest, error) {
		var proof signedReleaseManifest
		trust := download.Trust{
			Product: p.ReleaseProduct, PublicKey: p.PublicKey,
			KeepEvidence: func(manifest, signature string) {
				proof = signedReleaseManifest{manifest: manifest, signature: signature}
			},
		}
		artifact, err := download.Fetch(ctx, p.Owner, p.Repository, p.Tag, p.ArtifactName, p.MaxBytes, transport, workspace, &trust, errs)
		return artifact, proof, err
	}
}

// PrepareVersion stages one unpublished version under an empty,
// caller-owned private workspace. The caller supplies trusted, stable ancestors,
// exclusion, and cleanup of the entire workspace on every outcome. No record,
// launcher or published version is consulted or changed here.
// errs must bind the root sentinel pointers.
func PrepareVersion(ctx context.Context, workspace string, policy PreparedPolicy, acquire AcquireRelease, errs download.Errors) (_ string, err error) {
	if err := CheckEvidenceSupport(ctx); err != nil {
		return "", err
	}
	limit, err := policy.PreparationLimit(errs)
	if err != nil {
		return "", err
	}
	parent, err := os.OpenFile(workspace, PreparationDirFlags, 0)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	info, err := parent.Stat()
	if err != nil {
		return "", err
	}
	device := preparationDevice(info)
	if err := checkPreparationEntry(parent, info, os.ModeDir, 0700, device); err != nil {
		return "", err
	}
	if info.Mode().Perm() != 0700 {
		return "", os.ErrPermission
	}
	bounded := policy
	bounded.MaxBytes = limit
	artifact, proof, err := acquire(ctx, bounded, workspace)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	path := filepath.Join(workspace, policy.Tag)
	if err := os.Mkdir(path, 0700); err != nil {
		return "", err
	}
	snapshot, err := extractPreparedSnapshot(ctx, artifact, path, policy.Executable, policy.Notices, errs)
	if err != nil {
		return "", err
	}
	if err := storePreparedEvidence(ctx, parent, policy.Tag, proof, snapshot, device); err != nil {
		return "", err
	}
	// Verify the actual private tree that would be handed off, using the same
	// read-only boundary later callers use before operating on a retained tree.
	if err := ReauthorizeVersion(ctx, parent, policy, errs); err != nil {
		return "", err
	}
	return path, nil
}

func storePreparedEvidence(ctx context.Context, parent *os.File, tag string, proof signedReleaseManifest, snapshot []byte, device int32) (err error) {
	version, _, err := openPreparedEntry(parent, tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	if err := unix.Mkdirat(int(version.Fd()), preparedEvidenceDir, 0700); err != nil {
		return err
	}
	dir, _, err := openPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	for _, file := range []archive.File{
		{Name: preparedManifest, Data: []byte(proof.manifest), Mode: 0600},
		{Name: preparedSignature, Data: []byte(proof.signature), Mode: 0600},
		{Name: preparedArchive, Data: snapshot, Mode: 0600},
	} {
		if err := writePreparedFile(ctx, int(dir.Fd()), file); err != nil {
			return fmt.Errorf("retain %q: %w", file.Name, err)
		}
	}
	return nil
}

// ReauthorizeVersion reads only parent/<policy.Tag>. The caller
// supplies the already opened workspace or versions directory on the intended
// managed volume, with trusted ancestors and exclusion held through subsequent
// use. This verifies contents, not freshness or permission to publish/activate.
// errs must bind the root sentinel pointers.
func ReauthorizeVersion(ctx context.Context, parent *os.File, policy PreparedPolicy, errs download.Errors) (err error) {
	if err := CheckEvidenceSupport(ctx); err != nil {
		return err
	}
	limit, err := policy.archiveLimit(errs)
	if err != nil {
		return err
	}
	expected, err := policy.payloadNames(errs)
	if err != nil {
		return err
	}
	info, err := parent.Stat()
	if err != nil {
		return err
	}
	device := preparationDevice(info)
	if err := checkPreparationEntry(parent, info, os.ModeDir, 0500, device); err != nil {
		return err
	}
	version, _, err := openPreparedEntry(parent, policy.Tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	if err := exactPreparedEntries(version, append([]string{preparedEvidenceDir, policy.Executable}, policy.Notices...)...); err != nil {
		return err
	}
	dir, _, err := openPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	if err := exactPreparedEntries(dir, preparedManifest, preparedSignature, preparedArchive); err != nil {
		return err
	}
	manifest, err := readPreparedEntry(ctx, dir, preparedManifest, 0600, release.MaxChecksumBytes, device, errs)
	if err != nil {
		return err
	}
	signature, err := readPreparedEntry(ctx, dir, preparedSignature, 0600, authenticity.MaxSignatureBytes, device, errs)
	if err != nil {
		return err
	}
	if err := download.VerifyManifest(policy.PublicKey, manifest, signature, policy.Owner, policy.Repository, policy.ReleaseProduct, policy.Tag, errs.Authentication); err != nil {
		return err
	}
	digest, err := download.ParseChecksums(string(manifest), policy.ArtifactName, errs)
	if err != nil {
		return err
	}
	archive, err := readPreparedEntry(ctx, dir, preparedArchive, 0600, limit, device, errs)
	if err != nil {
		return err
	}
	if sha256.Sum256(archive) != digest {
		return *errs.ChecksumMismatch
	}
	files, err := readPreparedArchive(ctx, archive, expected, errs)
	if err != nil {
		return fmt.Errorf("read retained preparation archive: %w", err)
	}
	for _, file := range files {
		got, err := readPreparedEntry(ctx, version, file.Name, file.Mode, int64(len(file.Data)), device, errs)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, file.Data) {
			return fmt.Errorf("verify prepared %q: %w", file.Name, *errs.ChecksumMismatch)
		}
		if file.Name == policy.Executable {
			if err := validatePreparedMachO(ctx, bytes.NewReader(got), int64(len(got))); err != nil {
				return fmt.Errorf("validate prepared executable: %w", err)
			}
		}
	}
	return ctx.Err()
}

// retireEvidence removes evidence only for the Previous authenticated by this
// transaction, after the new record is synced. It does not discover obsolete evidence.
func retireEvidence(versions *os.File, tag string, device int32) (err error) {
	version, _, err := openPreparedEntry(versions, tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	proof, _, err := openPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, proof.Close()) }()
	names := []string{preparedManifest, preparedSignature, preparedArchive}
	if err := exactPreparedEntries(proof, names...); err != nil {
		return err
	}
	// Recheck all types, modes and ownership before unlinking any known file.
	for _, name := range names {
		f, _, err := openPreparedEntry(proof, name, 0, 0600, device)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	for _, name := range names {
		if err := unix.Unlinkat(int(proof.Fd()), name, 0); err != nil {
			return fmt.Errorf("skeleupdate: retire evidence file %q: %w", name, err)
		}
	}
	if err := unix.Unlinkat(int(version.Fd()), preparedEvidenceDir, unix.AT_REMOVEDIR); err != nil {
		return fmt.Errorf("skeleupdate: retire evidence directory for %q: %w", tag, err)
	}
	return version.Sync()
}

// syncPreparedVersion flushes the known files and directories before rename.
// The preparation path must already have verified exact entries, modes and bytes.
func syncPreparedVersion(parent *os.File, policy PreparedPolicy, device int32) (err error) {
	version, _, err := openPreparedEntry(parent, policy.Tag, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, version.Close()) }()
	syncFile := func(dir *os.File, name string, mode os.FileMode) error {
		f, _, err := openPreparedEntry(dir, name, 0, mode, device)
		if err != nil {
			return err
		}
		return errors.Join(f.Sync(), f.Close())
	}
	if err := syncFile(version, policy.Executable, 0700); err != nil {
		return err
	}
	for _, name := range policy.Notices {
		if err := syncFile(version, name, 0600); err != nil {
			return err
		}
	}
	evidence, _, err := openPreparedEntry(version, preparedEvidenceDir, os.ModeDir, 0700, device)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, evidence.Close()) }()
	for _, name := range []string{preparedManifest, preparedSignature, preparedArchive} {
		if err := syncFile(evidence, name, 0600); err != nil {
			return err
		}
	}
	if err := evidence.Sync(); err != nil {
		return err
	}
	return version.Sync()
}

// LocalRelease pins the source directory once. Only verified bytes cross into
// the private workspace; extraction and retention never reopen the source.
// errs must bind the root sentinel pointers.
func LocalRelease(directory string, errs download.Errors) AcquireRelease {
	return func(ctx context.Context, cfg PreparedPolicy, workspace string) (_ download.Artifact, _ signedReleaseManifest, err error) {
		var artifact download.Artifact
		var proof signedReleaseManifest
		source, err := os.OpenFile(directory, PreparationDirFlags, 0)
		if err != nil {
			return artifact, proof, err
		}
		defer func() { err = errors.Join(err, source.Close()) }()
		manifest, err := readLocalMaterial(ctx, source, preparedManifest, release.MaxChecksumBytes, errs)
		if err != nil {
			return artifact, proof, err
		}
		signature, err := readLocalMaterial(ctx, source, preparedSignature, authenticity.MaxSignatureBytes, errs)
		if err != nil {
			return artifact, proof, err
		}
		if err := download.VerifyManifest(cfg.PublicKey, manifest, signature, cfg.Owner, cfg.Repository, cfg.ReleaseProduct, cfg.Tag, errs.Authentication); err != nil {
			return artifact, proof, err
		}
		digest, err := download.ParseChecksums(string(manifest), cfg.ArtifactName, errs)
		if err != nil {
			return artifact, proof, err
		}
		archive, err := readLocalMaterial(ctx, source, cfg.ArtifactName, cfg.MaxBytes, errs)
		if err != nil {
			return artifact, proof, err
		}
		if sha256.Sum256(archive) != digest {
			return artifact, proof, *errs.ChecksumMismatch
		}
		if err := ctx.Err(); err != nil {
			return artifact, proof, err
		}
		file, err := os.CreateTemp(workspace, "skeleupdate-*")
		if err != nil {
			return artifact, proof, err
		}
		defer func() { err = errors.Join(err, file.Close()) }()
		if _, err := file.Write(archive); err != nil {
			return artifact, proof, err
		}
		return download.Artifact{
			Path: file.Name(), Size: int64(len(archive)), SHA256: fmt.Sprintf("%x", digest),
		}, signedReleaseManifest{manifest: string(manifest), signature: string(signature)}, nil
	}
}

func readLocalMaterial(ctx context.Context, dir *os.File, name string, limit int64, errs download.Errors) (_ []byte, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, info, err := openPreparationEntry(dir, name, 0)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return readSizedPreparation(ctx, f, info.Size(), limit, errs)
}
