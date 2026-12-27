package skeleupdate

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/mod/semver"
)

// Config describes the repository, installed version, and expected release asset.
type Config struct {
	Owner          string
	Repository     string
	CurrentVersion string
	AssetName      func(tag string) string
}

// Status describes the installed version relative to the latest stable release.
// The zero value is reserved for an invalid or uninitialized result.
type Status uint8

const (
	UpToDate Status = iota + 1
	UpdateAvailable
	Ahead
)

// Result reports the version comparison and, for an upgrade, its asset name.
type Result struct {
	CurrentVersion string
	LatestVersion  string
	Status         Status
	AssetName      string
}

// Selection errors report an invalid installed version or an unusable release or asset.
var (
	ErrInvalidVersion   = errors.New("skeleupdate: invalid version")
	ErrNoStableRelease  = errors.New("skeleupdate: no stable release")
	ErrAmbiguousRelease = errors.New("skeleupdate: ambiguous latest stable release")
	ErrAssetNotFound    = errors.New("skeleupdate: compatible uploaded asset not found")
	ErrAmbiguousAsset   = errors.New("skeleupdate: ambiguous compatible uploaded asset")
)

type release struct {
	ID         int64   `json:"id"`
	Tag        string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

type asset struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

func validateVersion(version string) error {
	if fullVersion(version) == "" {
		return fmt.Errorf("%w: %q", ErrInvalidVersion, version)
	}
	return nil
}

// fullVersion returns the v-prefixed form for semver, or an empty string on failure.
func fullVersion(version string) string {
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	core := version
	if end := strings.IndexAny(version, "-+"); end >= 0 {
		core = version[:end]
	}
	// x/mod/semver also accepts vMAJOR and vMAJOR.MINOR; require all three parts.
	if strings.Count(core, ".") != 2 || !semver.IsValid(version) {
		return ""
	}
	return version
}

func selectRelease(cfg Config, releases []release) (Result, error) {
	var latest release
	var latestVersion string
	var ambiguous bool
	for _, candidate := range releases {
		if candidate.Draft || candidate.Prerelease {
			continue
		}
		version := fullVersion(candidate.Tag)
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
	if latestVersion == "" {
		return Result{}, ErrNoStableRelease
	}

	result := Result{CurrentVersion: cfg.CurrentVersion, LatestVersion: latest.Tag}
	switch semver.Compare(fullVersion(cfg.CurrentVersion), latestVersion) {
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
