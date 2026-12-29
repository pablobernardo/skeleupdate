package skeleupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
)

const defaultMaxDownload = 128 << 20

// Download fetches the exact stable tag and verifies the uploaded artifact
// against SHA256SUMS from the same release. It does not authenticate the publisher.
// A two-minute deadline covers the operation, shortened by ctx. On success the
// caller owns the temporary file and must remove it when finished. On error
// Download returns a zero DownloadedArtifact. Download clones http.DefaultTransport
// (which must be a non-nil *http.Transport) and uses HTTP/1 without connection
// reuse to prevent automatic retries. On Windows it returns errors.ErrUnsupported
// wrapped with an explanation before any network or file access.
//
// The deadline cannot interrupt blocked filesystem calls.
func Download(ctx context.Context, cfg DownloadConfig) (DownloadedArtifact, error) {
	if runtime.GOOS == "windows" {
		return DownloadedArtifact{}, fmt.Errorf("skeleupdate: Download on Windows cannot guarantee private temporary files: %w", errors.ErrUnsupported)
	}
	return download(ctx, cfg, nil, "")
}

func download(ctx context.Context, cfg DownloadConfig, transport http.RoundTripper, tempDir string) (DownloadedArtifact, error) {
	return downloadWithTempSetup(ctx, cfg, lookupManifest, transport, func() (string, error) { return protectedTempDir(tempDir) }, os.CreateTemp)
}

type manifestLookup func(context.Context, *github.AssetClient, DownloadConfig) (github.ReleaseAsset, []byte, error)

func lookupManifest(ctx context.Context, client *github.AssetClient, cfg DownloadConfig) (github.ReleaseAsset, []byte, error) {
	assets, err := client.Lookup(ctx, cfg.Owner, cfg.Repository, cfg.Tag, cfg.AssetName)
	if err != nil {
		return github.ReleaseAsset{}, nil, downloadError(err)
	}
	return readManifest(ctx, client, cfg, assets)
}

func readManifest(ctx context.Context, client *github.AssetClient, cfg DownloadConfig, assets github.ReleaseAssets) (github.ReleaseAsset, []byte, error) {
	var sums bytes.Buffer
	if _, err := client.Copy(ctx, cfg.Owner, cfg.Repository, assets.Checksums, &sums, release.MaxChecksumBytes); err != nil {
		return github.ReleaseAsset{}, nil, fmt.Errorf("read SHA256SUMS: %w", downloadError(err))
	}
	return assets.Artifact, sums.Bytes(), nil
}

func downloadWithTempSetup(ctx context.Context, cfg DownloadConfig, lookup manifestLookup, transport http.RoundTripper, resolveDir func() (string, error), createFile func(string, string) (*os.File, error)) (result DownloadedArtifact, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return result, err
	}
	if cfg.MaxBytes < 0 || !release.ValidAssetBasename(cfg.AssetName) {
		return result, ErrInvalidConfig
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = defaultMaxDownload
	}

	standard, ok := transport.(*http.Transport)
	if transport == nil {
		standard, ok = http.DefaultTransport.(*http.Transport)
		if !ok {
			return result, errors.New("skeleupdate: Download requires http.DefaultTransport to be a *http.Transport")
		}
	}
	if ok {
		if standard == nil {
			return result, errors.New("skeleupdate: nil HTTP transport")
		}
		// net/http can replay a GET on a reused connection or over HTTP/2.
		// Apply the no-retry policy only to this operation's transport.
		singleAttempt := standard.Clone()
		singleAttempt.DisableKeepAlives = true
		singleAttempt.Protocols = new(http.Protocols)
		singleAttempt.Protocols.SetHTTP1(true)
		singleAttempt.TLSNextProto = nil
		if singleAttempt.TLSClientConfig != nil {
			singleAttempt.TLSClientConfig.NextProtos = []string{"http/1.1"}
		}
		transport = singleAttempt
	}

	client := github.NewAssetClient(transport, ErrRateLimited)
	artifact, sums, err := lookup(ctx, client, cfg)
	if err != nil {
		return result, err
	}
	expected, err := parseChecksums(string(sums), cfg.AssetName)
	if err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}

	file, err := waitForTempArtifact(ctx, resolveDir, createFile)
	if err != nil {
		return result, err
	}
	defer func() {
		err = finishTempArtifact(ctx, file, err)
		if err != nil {
			result = DownloadedArtifact{}
		}
	}()

	hash := sha256.New()
	size, err := client.Copy(ctx, cfg.Owner, cfg.Repository, artifact, io.MultiWriter(file, hash), cfg.MaxBytes)
	digest := hash.Sum(nil)
	if err != nil {
		err = downloadError(err)
	} else if !bytes.Equal(digest, expected[:]) {
		err = ErrChecksumMismatch
	}
	if err != nil {
		return result, err
	}
	return DownloadedArtifact{Path: file.Name(), Size: size, SHA256: hex.EncodeToString(digest)}, nil
}

func waitForTempArtifact(ctx context.Context, resolveDir func() (string, error), createFile func(string, string) (*os.File, error)) (*os.File, error) {
	ready := make(chan *os.File)  // The receiver owns the file only after handoff.
	failed := make(chan error, 1) // Preserve errors already reported when cancellation wins.
	go func() {
		if ctx.Err() != nil {
			return
		}
		dir, err := resolveDir()
		if err != nil {
			failed <- fmt.Errorf("check temporary directory: %w", err)
			return
		}
		if ctx.Err() != nil {
			return
		}
		file, err := createFile(dir, "skeleupdate-*")
		if err != nil {
			failed <- fmt.Errorf("create temporary artifact: %w", err)
			return
		}
		if ctx.Err() == nil {
			select {
			case ready <- file:
				return
			case <-ctx.Done():
			}
		}
		// The caller no longer waits for cleanup or its errors.
		_ = finishTempArtifact(ctx, file, ctx.Err())
	}()

	var err error
	select {
	case file := <-ready:
		return file, nil
	case err = <-failed:
	case <-ctx.Done():
		select {
		case err = <-failed:
		default:
		}
	}
	if cause := ctx.Err(); cause != nil {
		return nil, errors.Join(err, cause)
	}
	return nil, err
}

func finishTempArtifact(ctx context.Context, file *os.File, err error) error {
	// Compare while the original file is still open, so a replacement
	// cannot reuse its identity. Do not remove a replacement path.
	opened, statErr := file.Stat()
	named, pathErr := os.Lstat(file.Name())
	if closeErr := file.Close(); closeErr != nil {
		err = errors.Join(err, fmt.Errorf("close temporary artifact: %w", closeErr))
	}
	if cause := ctx.Err(); cause != nil && !errors.Is(err, cause) {
		err = errors.Join(err, cause)
	}
	switch {
	case statErr != nil || pathErr != nil:
		err = errors.Join(err, fmt.Errorf("verify temporary artifact path: %w", errors.Join(statErr, pathErr)))
	case !os.SameFile(opened, named):
		err = errors.Join(err, errors.New("skeleupdate: temporary artifact path was replaced"))
	case err != nil:
		if removeErr := os.Remove(file.Name()); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remove temporary artifact: %w", removeErr))
		}
	}
	return err
}

func protectedTempDir(dir string) (string, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		return filepath.Abs(resolved)
	}
	if !filepath.IsAbs(resolved) {
		absolute, err := filepath.Abs(resolved)
		if err != nil {
			return "", err
		}
		// Making a relative path absolute can introduce symlinks from the working directory.
		resolved, err = filepath.EvalSymlinks(absolute)
		if err != nil {
			return "", err
		}
	}
	if err := checkTempDirPath(resolved, os.Lstat); err != nil {
		return "", err
	}
	return resolved, nil
}

// checkTempDirPath requires a resolved absolute path. Check each parent before
// looking up its child so no lookup descends through an unchecked component.
func checkTempDirPath(dir string, lstat func(string) (os.FileInfo, error)) error {
	paths := []string{dir}
	for path := dir; path != filepath.Dir(path); {
		path = filepath.Dir(path)
		paths = append(paths, path)
	}
	for i := len(paths) - 1; i >= 0; i-- {
		path := paths[i]
		info, err := lstat(path)
		if err != nil {
			return err
		}
		mode := info.Mode()
		if !mode.IsDir() || !trustedTempDirOwner(info) || mode.Perm()&0022 != 0 && mode&os.ModeSticky == 0 {
			return fmt.Errorf("unsafe temporary directory %q: %w", path, os.ErrPermission)
		}
	}
	return nil
}

func downloadError(err error) error {
	var identity error
	switch {
	case errors.Is(err, github.ErrInvalidConfig):
		identity = ErrInvalidConfig
	case errors.Is(err, github.ErrReleaseNotFound):
		identity = ErrReleaseNotFound
	case errors.Is(err, github.ErrChecksumAssetNotFound):
		return fmt.Errorf("%w: %w: %w", ErrChecksumNotFound, ErrAssetNotFound, err)
	case errors.Is(err, github.ErrAmbiguousChecksumAsset):
		return fmt.Errorf("%w: %w: %w", ErrAmbiguousChecksum, ErrAmbiguousAsset, err)
	case errors.Is(err, github.ErrAssetNotFound):
		identity = ErrAssetNotFound
	case errors.Is(err, github.ErrAmbiguousAsset):
		identity = ErrAmbiguousAsset
	case errors.Is(err, github.ErrAssetTooLarge):
		identity = ErrDownloadTooLarge
	case errors.Is(err, io.ErrUnexpectedEOF):
		identity = ErrIncompleteDownload
	default:
		return err
	}
	return fmt.Errorf("%w: %w", identity, err)
}
