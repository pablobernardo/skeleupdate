package skeleupdate

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

// ErrIncompleteDiscovery means the lookup could not establish availability.
// The underlying request error, if any, is preserved for errors.Is.
var ErrIncompleteDiscovery = errors.New("skeleupdate: incomplete release discovery")

// FindUpdate returns the original tag of the highest newer stable release
// with the exact uploaded asset requested by cfg.AssetName. An empty tag
// with nil error means no newer asset was available. No stable releases
// yields ErrNoStableRelease. Unlike Check, this may call AssetName for
// several tags. It neither authenticates nor authorizes the release.
func FindUpdate(ctx context.Context, cfg Config) (string, error) {
	return findUpdate(ctx, cfg, "https://api.github.com")
}

func findUpdate(ctx context.Context, cfg Config, baseURL string) (string, error) {
	if err := validateCheck(ctx, cfg); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// A reused connection can transparently replay a GET after a failure.
	// Use a fresh HTTP/1 connection per page to bound actual requests.
	client := releaseClient()
	client.Transport = &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}
	inventory := github.NewInventory(client, baseURL, cfg.Owner, cfg.Repository, &ErrRateLimited)
	releases, err := inventory.Releases(ctx)
	if err != nil {
		return "", errors.Join(ErrIncompleteDiscovery, err)
	}
	seen := make(map[int64]bool)
	for _, release := range releases {
		if seen[release.ID] {
			return "", ErrAmbiguousRelease
		}
		seen[release.ID] = true
	}
	current := release.FullVersion(cfg.CurrentVersion)
	candidate, version, ambiguous := highestStable(releases)
	if version == "" {
		return "", ErrNoStableRelease
	}
	for version != "" && semver.Compare(version, current) > 0 {
		if ambiguous {
			return "", ErrAmbiguousRelease
		}
		name := cfg.AssetName(candidate.Tag)
		if name == "" {
			return "", ErrInvalidConfig
		}
		advertised, err := uploaded(candidate.Assets, name)
		if err != nil {
			return "", err
		}
		assets, err := inventory.Assets(ctx, candidate.ID, name)
		if err != nil {
			return "", errors.Join(ErrIncompleteDiscovery, err)
		}
		found, err := uploaded(assets, name)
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
			return "", ErrIncompleteDiscovery
		}
		// At most four asset requests remain after listing releases.
		releases = slices.DeleteFunc(releases, func(r github.Release) bool { return r.ID == candidate.ID })
		candidate, version, ambiguous = highestStable(releases)
	}
	return "", ctx.Err()
}

func uploaded(assets []github.Asset, name string) (bool, error) {
	found := false
	for _, asset := range assets {
		if asset.Name != name {
			continue
		}
		if found {
			return false, ErrAmbiguousAsset
		}
		if asset.State != "uploaded" {
			return false, ErrIncompleteDiscovery
		}
		found = true
	}
	return found, nil
}
