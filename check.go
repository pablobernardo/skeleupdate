package skeleupdate

import (
	"context"
	"errors"

	"github.com/pablobernardo/skeleupdate/internal/discovery"
)

// ErrInvalidConfig identifies invalid repository coordinates or a missing asset selector.
var ErrInvalidConfig = errors.New("skeleupdate: invalid configuration")

// ErrRateLimited indicates that GitHub refused the request because of a rate limit.
var ErrRateLimited = errors.New("github releases: rate limited")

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

// Check compares an installed version with the highest stable public release.
// The GitHub lookup has a ten-second total deadline, shortened by ctx.
// On failure Check returns a zero Result.
func Check(ctx context.Context, cfg Config) (Result, error) {
	return check(ctx, cfg, "https://api.github.com")
}

func check(ctx context.Context, cfg Config, baseURL string) (Result, error) {
	tag, asset, comparison, err := discovery.Check(ctx, baseURL, cfg.Owner, cfg.Repository, cfg.CurrentVersion, cfg.AssetName, discoveryErrors())
	if err != nil || tag == "" {
		return Result{}, err
	}
	var status Status
	switch comparison {
	case -1:
		status = UpdateAvailable
	case 0:
		status = UpToDate
	case 1:
		status = Ahead
	}
	return Result{CurrentVersion: cfg.CurrentVersion, LatestVersion: tag, Status: status, AssetName: asset}, nil
}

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
	return discovery.FindUpdate(ctx, baseURL, cfg.Owner, cfg.Repository, cfg.CurrentVersion, cfg.AssetName, discoveryErrors())
}

func discoveryErrors() discovery.Errors {
	return discovery.Errors{
		InvalidConfig:       &ErrInvalidConfig,
		InvalidVersion:      &ErrInvalidVersion,
		RateLimited:         &ErrRateLimited,
		NoStableRelease:     &ErrNoStableRelease,
		AmbiguousRelease:    &ErrAmbiguousRelease,
		AssetNotFound:       &ErrAssetNotFound,
		AmbiguousAsset:      &ErrAmbiguousAsset,
		IncompleteDiscovery: &ErrIncompleteDiscovery,
	}
}
