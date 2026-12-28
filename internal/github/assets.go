// Package github fetches public GitHub release metadata and asset bytes.
// Transport and matching metadata do not establish publisher authenticity or
// authorize installation or execution.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/pablobernardo/skeleupdate/internal/authenticity"
	"golang.org/x/mod/semver"
)

// Classifications for the public download API. Transport errors are sanitized
// separately; do not use remote response text to classify a failure.
var (
	ErrInvalidConfig          = errors.New("github assets: invalid repository coordinates, stable tag or asset name")
	ErrReleaseNotFound        = errors.New("github assets: release not found")
	ErrAssetNotFound          = errors.New("github assets: uploaded artifact not found")
	ErrAmbiguousAsset         = errors.New("github assets: ambiguous uploaded artifact")
	ErrChecksumAssetNotFound  = errors.New("github assets: uploaded SHA256SUMS not found")
	ErrAmbiguousChecksumAsset = errors.New("github assets: ambiguous uploaded SHA256SUMS")
	ErrInvalidSignatureAsset  = errors.New("github assets: signature shares an asset ID")
	errMetadataTooLarge       = fmt.Errorf("github assets: metadata exceeds size limit: %w", ErrAssetTooLarge)
)

// AssetClient reads metadata and bytes without using a cookie jar or credentials.
type AssetClient struct {
	transport   http.RoundTripper
	rateLimited error
}

// NewAssetClient uses transport for this instance only (nil uses the standard
// default transport). Rate-limit responses wrap rateLimited when it is non-nil.
func NewAssetClient(transport http.RoundTripper, rateLimited error) *AssetClient {
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &AssetClient{transport: transport, rateLimited: rateLimited}
}

// ReleaseAsset identifies an uploaded asset and its exact size in bytes.
type ReleaseAsset struct{ ID, Size int64 }

// ReleaseAssets pairs the requested asset with SHA256SUMS from the same release.
type ReleaseAssets struct{ Artifact, Checksums, signature ReleaseAsset }

// MaxChecksumBytes caps the SHA256SUMS asset for both download paths.
const MaxChecksumBytes = 64 << 10

const signatureName = "SHA256SUMS.minisig"

// LookupSigned also fetches the detached signature, without trusting it.
func (c *AssetClient) LookupSigned(ctx context.Context, owner, repo, tag, name string) (ReleaseAssets, []byte, error) {
	if name == signatureName {
		return ReleaseAssets{}, nil, ErrInvalidConfig
	}
	assets, err := c.lookup(ctx, owner, repo, tag, name, true)
	if err != nil {
		return ReleaseAssets{}, nil, err
	}
	if assets.Checksums.Size > MaxChecksumBytes {
		return ReleaseAssets{}, nil, ErrAssetTooLarge
	}
	var signature bytes.Buffer
	if _, err := c.Copy(ctx, owner, repo, assets.signature, &signature, authenticity.MaxSignatureBytes); err != nil {
		return ReleaseAssets{}, nil, fmt.Errorf("read %s: %w", signatureName, err)
	}
	return assets, signature.Bytes(), nil
}

// Lookup reads at most 2 MiB of metadata for the exact stable tag, with no
// redirects or fallback. On failure it returns a zero ReleaseAssets.
func (c *AssetClient) Lookup(ctx context.Context, owner, repo, tag, name string) (ReleaseAssets, error) {
	return c.lookup(ctx, owner, repo, tag, name, false)
}

func (c *AssetClient) lookup(ctx context.Context, owner, repo, tag, name string, signed bool) (result ReleaseAssets, err error) {
	base, err := assetReleaseURL(owner, repo)
	if err != nil {
		return result, err
	}
	version := "v" + strings.TrimPrefix(tag, "v")
	core, _, _ := strings.Cut(version, "+")
	if !semver.IsValid(version) || strings.Count(core, ".") != 2 || semver.Prerelease(version) != "" || name == "" || name == "SHA256SUMS" {
		return result, ErrInvalidConfig
	}
	resp, err := c.get(ctx, base+"/tags/"+url.PathEscape(tag), "application/vnd.github+json", 0)
	if err != nil {
		var status assetHTTPStatus
		if errors.As(err, &status) && status == http.StatusNotFound {
			err = errors.Join(ErrReleaseNotFound, err)
		}
		return result, err
	}
	defer func() {
		finishAssetResponse(ctx, resp, &err)
		if err != nil {
			result = ReleaseAssets{}
		}
	}()

	if resp.ContentLength > githubMaxBody {
		return result, errMetadataTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(assetBody{ctx, resp.Body}, githubMaxBody+1))
	if err != nil {
		return result, err
	}
	if len(data) > githubMaxBody {
		return result, errMetadataTooLarge
	}
	if int64(len(data)) < resp.ContentLength {
		return result, errAssetTruncated
	}
	return matchReleaseAssets(data, tag, name, signed)
}

func assetReleaseURL(owner, repo string) (string, error) {
	const allowed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_."
	for _, segment := range []string{owner, repo} {
		if segment == "" || segment == "." || segment == ".." || strings.Trim(segment, allowed) != "" {
			return "", ErrInvalidConfig
		}
	}
	return "https://api.github.com/repos/" + owner + "/" + repo + "/releases", nil
}

func matchReleaseAssets(data []byte, tag, name string, signed bool) (ReleaseAssets, error) {
	var release struct {
		ID         int64  `json:"id"`
		Tag        string `json:"tag_name"`
		Draft      *bool  `json:"draft"`
		Prerelease *bool  `json:"prerelease"`
		Assets     []struct {
			Name  string `json:"name"`
			State string `json:"state"`
			ID    int64  `json:"id"`
			Size  *int64 `json:"size"`
		} `json:"assets"`
	}
	invalid := errors.New("github assets: invalid release metadata")
	if json.Unmarshal(data, &release) != nil || release.ID <= 0 || release.Tag != tag ||
		release.Draft == nil || *release.Draft || release.Prerelease == nil || *release.Prerelease || release.Assets == nil {
		return ReleaseAssets{}, invalid
	}
	var result ReleaseAssets
	for _, asset := range release.Assets {
		if asset.Name == "" || asset.State == "" {
			return ReleaseAssets{}, invalid
		}
		if asset.State != "uploaded" {
			continue
		}
		var slot *ReleaseAsset
		switch asset.Name {
		case name:
			slot = &result.Artifact
		case "SHA256SUMS":
			slot = &result.Checksums
		case signatureName:
			if !signed {
				continue
			}
			slot = &result.signature
		default:
			continue
		}
		if slot.ID != 0 {
			if asset.Name == "SHA256SUMS" {
				return ReleaseAssets{}, ErrAmbiguousChecksumAsset
			}
			return ReleaseAssets{}, ErrAmbiguousAsset
		}
		if asset.ID <= 0 || asset.Size == nil || *asset.Size < 0 {
			return ReleaseAssets{}, invalid
		}
		*slot = ReleaseAsset{ID: asset.ID, Size: *asset.Size}
	}
	if result.Artifact.ID == 0 {
		return ReleaseAssets{}, ErrAssetNotFound
	}
	if result.Checksums.ID == 0 {
		return ReleaseAssets{}, ErrChecksumAssetNotFound
	}
	if result.Artifact.ID == result.Checksums.ID {
		return ReleaseAssets{}, invalid
	}
	if signed {
		switch result.signature.ID {
		case 0:
			return ReleaseAssets{}, fmt.Errorf("%s: %w", signatureName, ErrAssetNotFound)
		case result.Artifact.ID, result.Checksums.ID:
			return ReleaseAssets{}, ErrInvalidSignatureAsset
		}
	}
	return result, nil
}
