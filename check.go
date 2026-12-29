package skeleupdate

import (
	"context"
	"net/http"
	"time"

	"github.com/pablobernardo/skeleupdate/internal/github"
	"github.com/pablobernardo/skeleupdate/internal/release"
)

// Check compares an installed version with the highest stable public release.
// The GitHub lookup has a ten-second total deadline, shortened by ctx.
// On failure Check returns a zero Result.
func Check(ctx context.Context, cfg Config) (Result, error) {
	return check(ctx, cfg, "https://api.github.com")
}

func check(ctx context.Context, cfg Config, baseURL string) (Result, error) {
	if err := validateCheck(ctx, cfg); err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	releases, err := github.FetchReleases(ctx, releaseClient(), baseURL, cfg.Owner, cfg.Repository, &ErrRateLimited)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return selectRelease(cfg, releases)
}

func validateCheck(ctx context.Context, cfg Config) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if cfg.AssetName == nil || !release.ValidSegment(cfg.Owner) || !release.ValidSegment(cfg.Repository) {
		return ErrInvalidConfig
	}
	return validateVersion(cfg.CurrentVersion)
}

func releaseClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
