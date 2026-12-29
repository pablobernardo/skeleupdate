package skeleupdate

import (
	"fmt"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
	"golang.org/x/mod/semver"
)

func validateVersion(version string) error {
	if release.FullVersion(version) == "" {
		return fmt.Errorf("%w: %q", ErrInvalidVersion, version)
	}
	return nil
}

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

func selectRelease(cfg Config, releases []github.Release) (Result, error) {
	latest, latestVersion, ambiguous := highestStable(releases)
	if latestVersion == "" {
		return Result{}, ErrNoStableRelease
	}

	result := Result{CurrentVersion: cfg.CurrentVersion, LatestVersion: latest.Tag}
	switch semver.Compare(release.FullVersion(cfg.CurrentVersion), latestVersion) {
	case 0:
		result.Status = UpToDate
		return result, nil
	case 1:
		result.Status = Ahead
		return result, nil
	}
	if ambiguous {
		return Result{}, ErrAmbiguousRelease
	}

	name := cfg.AssetName(latest.Tag)
	var found bool
	for _, candidate := range latest.Assets {
		if candidate.Name != name || candidate.State != "uploaded" {
			continue
		}
		if found {
			return Result{}, fmt.Errorf("%w: %q in %q", ErrAmbiguousAsset, name, latest.Tag)
		}
		found = true
	}
	if !found {
		return Result{}, fmt.Errorf("%w: %q in %q", ErrAssetNotFound, name, latest.Tag)
	}
	result.Status = UpdateAvailable
	result.AssetName = name
	return result, nil
}
