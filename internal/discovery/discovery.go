// Package discovery finds and selects stable releases using GitHub inventories.
package discovery

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

// Errors holds addresses of caller-owned sentinels. Read them at the failure
// site: an asset selector or a transport can synchronously replace a sentinel.
type Errors struct {
	InvalidConfig, InvalidVersion, RateLimited         *error
	NoStableRelease, AmbiguousRelease                  *error
	AssetNotFound, AmbiguousAsset, IncompleteDiscovery *error
}

// Check selects the highest stable tag and compares installed to it (-1, 0, or
// 1). Only an upgrade requires an asset match in the embedded release inventory.
func Check(ctx context.Context, baseURL, owner, repo, installed string, assetName func(string) string, errs Errors) (tag, asset string, comparison int, err error) {
	if err := validate(ctx, owner, repo, installed, assetName, errs); err != nil {
		return "", "", 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	releases, err := github.FetchReleases(ctx, releaseClient(), baseURL, owner, repo, errs.RateLimited)
	if err != nil {
		return "", "", 0, err
	}
	if err := ctx.Err(); err != nil {
		return "", "", 0, err
	}
	return selectRelease(installed, assetName, releases, errs)
}

// FindUpdate returns the highest newer stable tag with the exact requested asset.
func FindUpdate(ctx context.Context, baseURL, owner, repo, installed string, assetName func(string) string, errs Errors) (string, error) {
	if err := validate(ctx, owner, repo, installed, assetName, errs); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// A reused connection can transparently replay a GET after a failure.
	// Use a fresh HTTP/1 connection per page to bound actual requests.
	client := releaseClient()
	client.Transport = &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}
	inventory := github.NewInventory(client, baseURL, owner, repo, errs.RateLimited)
	releases, err := inventory.Releases(ctx)
	if err != nil {
		return "", errors.Join(*errs.IncompleteDiscovery, err)
	}
	seen := make(map[int64]bool)
	for _, release := range releases {
		if seen[release.ID] {
			return "", *errs.AmbiguousRelease
		}
		seen[release.ID] = true
	}
	current := release.FullVersion(installed)
	candidate, version, ambiguous := highestStable(releases)
	if version == "" {
		return "", *errs.NoStableRelease
	}
	for version != "" && semver.Compare(version, current) > 0 {
		if ambiguous {
			return "", *errs.AmbiguousRelease
		}
		name := assetName(candidate.Tag)
		if name == "" {
			return "", *errs.InvalidConfig
		}
		advertised, err := uploaded(candidate.Assets, name, errs)
		if err != nil {
			return "", err
		}
		assets, err := inventory.Assets(ctx, candidate.ID, name)
		if err != nil {
			return "", errors.Join(*errs.IncompleteDiscovery, err)
		}
		found, err := uploaded(assets, name, errs)
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if found {
			return candidate.Tag, nil
		}
		if advertised {
			return "", *errs.IncompleteDiscovery
		}
		// At most four asset requests remain after listing releases.
		releases = slices.DeleteFunc(releases, func(r github.Release) bool { return r.ID == candidate.ID })
		candidate, version, ambiguous = highestStable(releases)
	}
	return "", ctx.Err()
}

func validate(ctx context.Context, owner, repo, installed string, assetName func(string) string, errs Errors) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if assetName == nil || !release.ValidSegment(owner) || !release.ValidSegment(repo) {
		return *errs.InvalidConfig
	}
	return validateVersion(installed, errs.InvalidVersion)
}

func validateVersion(version string, invalidVersion *error) error {
	if release.FullVersion(version) == "" {
		return fmt.Errorf("%w: %q", *invalidVersion, version)
	}
	return nil
}

func releaseClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
