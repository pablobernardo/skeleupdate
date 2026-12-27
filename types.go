package skeleupdate

import "errors"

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
