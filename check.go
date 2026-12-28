// Package skeleupdate discovers stable GitHub releases and downloads artifacts
// with integrity checks or explicit publisher authentication.
package skeleupdate

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/pablobernardo/skeleupdate/internal/github"
)

// Check compares an installed version with the highest stable public release.
// The GitHub lookup has a ten-second total deadline, shortened by ctx.
// On failure Check returns a zero Result.
func Check(ctx context.Context, cfg Config) (Result, error) {
	return check(ctx, cfg, "https://api.github.com")
}

func check(ctx context.Context, cfg Config, baseURL string) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if cfg.AssetName == nil || !validSegment(cfg.Owner) || !validSegment(cfg.Repository) {
		return Result{}, ErrInvalidConfig
	}
	if err := validateVersion(cfg.CurrentVersion); err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	releases, err := github.FetchReleases(ctx, client, baseURL, cfg.Owner, cfg.Repository, &ErrRateLimited)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return selectRelease(cfg, releases)
}

func validSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.", r)) {
			return false
		}
	}
	return true
}
