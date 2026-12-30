package discovery

import (
	"fmt"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

func highestStable(releases []github.Release) (github.Release, string, bool) {
	var latest github.Release
	var latestVersion string
	var ambiguous bool
	for _, candidate := range releases {
		if candidate.Draft || candidate.Prerelease {
			continue
		}
		version := release.FullVersion(candidate.Tag)
		if version == "" || semver.Prerelease(version) != "" {
			continue
		}
		switch semver.Compare(version, latestVersion) {
		case 1:
			latest, latestVersion, ambiguous = candidate, version, false
		case 0:
			ambiguous = ambiguous || candidate.ID != latest.ID
			// Use a consistent spelling even if no upgrade is needed.
			if candidate.Tag < latest.Tag {
				latest, latestVersion = candidate, version
			}
		}
	}
	return latest, latestVersion, ambiguous
}

func selectRelease(current string, assetName func(string) string, releases []github.Release, errs Errors) (tag, asset string, comparison int, err error) {
	latest, latestVersion, ambiguous := highestStable(releases)
	if latestVersion == "" {
		return "", "", 0, *errs.NoStableRelease
	}

	comparison = semver.Compare(release.FullVersion(current), latestVersion)
	if comparison >= 0 {
		return latest.Tag, "", comparison, nil
	}
	if ambiguous {
		return "", "", 0, *errs.AmbiguousRelease
	}

	name := assetName(latest.Tag)
	var found bool
	for _, candidate := range latest.Assets {
		if candidate.Name != name || candidate.State != "uploaded" {
			continue
		}
		if found {
			return "", "", 0, fmt.Errorf("%w: %q in %q", *errs.AmbiguousAsset, name, latest.Tag)
		}
		found = true
	}
	if !found {
		return "", "", 0, fmt.Errorf("%w: %q in %q", *errs.AssetNotFound, name, latest.Tag)
	}
	return latest.Tag, name, comparison, nil
}

func uploaded(assets []github.Asset, name string, errs Errors) (bool, error) {
	found := false
	for _, asset := range assets {
		if asset.Name != name {
			continue
		}
		if found {
			return false, *errs.AmbiguousAsset
		}
		if asset.State != "uploaded" {
			return false, *errs.IncompleteDiscovery
		}
		found = true
	}
	return found, nil
}
