// Package github fetches public GitHub release metadata and asset bytes.
// Transport and matching metadata do not establish publisher authenticity or
// authorize installation or execution.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/mod/semver"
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
type ReleaseAssets struct{ Artifact, Checksums ReleaseAsset }

// Lookup reads at most 2 MiB of metadata for the exact stable tag, with no
// redirects or fallback. On failure it returns a zero ReleaseAssets.
func (c *AssetClient) Lookup(ctx context.Context, owner, repo, tag, name string) (result ReleaseAssets, err error) {
	base, err := assetReleaseURL(owner, repo)
	if err != nil {
		return result, err
	}
	version := "v" + strings.TrimPrefix(tag, "v")
	core, _, _ := strings.Cut(version, "+")
	if !semver.IsValid(version) || strings.Count(core, ".") != 2 || semver.Prerelease(version) != "" || name == "" || name == "SHA256SUMS" {
		return result, errors.New("github assets: invalid tag or asset name")
	}
	resp, err := c.get(ctx, base+"/tags/"+url.PathEscape(tag), "application/vnd.github+json", 0)
	if err != nil {
		return result, err
	}
	defer func() {
		finishAssetResponse(ctx, resp, &err)
		if err != nil {
			result = ReleaseAssets{}
		}
	}()

	if resp.ContentLength > githubMaxBody {
		return result, errors.New("github assets: metadata exceeds size limit")
	}
	data, err := io.ReadAll(io.LimitReader(assetBody{ctx, resp.Body}, githubMaxBody+1))
	if err != nil {
		return result, err
	}
	if len(data) > githubMaxBody {
		return result, errors.New("github assets: metadata exceeds size limit")
	}
	if int64(len(data)) < resp.ContentLength {
		return result, errAssetTruncated
	}
	return matchReleaseAssets(data, tag, name)
}

func assetReleaseURL(owner, repo string) (string, error) {
	const allowed = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_."
	for _, segment := range []string{owner, repo} {
		if segment == "" || segment == "." || segment == ".." || strings.Trim(segment, allowed) != "" {
			return "", errors.New("github assets: invalid repository coordinates")
		}
	}
	return "https://api.github.com/repos/" + owner + "/" + repo + "/releases", nil
}

func matchReleaseAssets(data []byte, tag, name string) (ReleaseAssets, error) {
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
		default:
			continue
		}
		if slot.ID != 0 {
			return ReleaseAssets{}, errors.New("github assets: ambiguous uploaded asset")
		}
		if asset.ID <= 0 || asset.Size == nil || *asset.Size < 0 {
			return ReleaseAssets{}, invalid
		}
		*slot = ReleaseAsset{ID: asset.ID, Size: *asset.Size}
	}
	if result.Artifact.ID == 0 || result.Checksums.ID == 0 {
		return ReleaseAssets{}, errors.New("github assets: uploaded artifact or SHA256SUMS not found")
	}
	if result.Artifact.ID == result.Checksums.ID {
		return ReleaseAssets{}, invalid
	}
	return result, nil
}
