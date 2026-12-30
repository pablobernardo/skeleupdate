package discovery

import (
	"errors"
	"testing"

	"github.com/pablobernardo/skeleupdate/internal/github"
)

func TestValidateVersion(t *testing.T) {
	invalidVersion := errors.New("invalid version")
	tests := []struct {
		name    string
		version string
		wantErr error
	}{
		{name: "full", version: "1.2.3"},
		{name: "prefixed", version: "v1.2.3"},
		{name: "prerelease and build", version: "v1.2.3-rc.1+build.2"},
		{name: "development", version: "dev", wantErr: invalidVersion},
		{name: "empty", wantErr: invalidVersion},
		{name: "major shorthand", version: "v1", wantErr: invalidVersion},
		{name: "minor shorthand", version: "1.2", wantErr: invalidVersion},
		{name: "leading zero", version: "v01.2.3", wantErr: invalidVersion},
		{name: "malformed prerelease", version: "v1.2.3-rc..1", wantErr: invalidVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateVersion(tt.version, &invalidVersion); !errors.Is(err, tt.wantErr) {
				t.Fatalf("validateVersion(%q) = %v, want %v", tt.version, err, tt.wantErr)
			}
		})
	}
}

func TestSelectRelease(t *testing.T) {
	const wanted = "skelefoo.tar.gz"
	noStableRelease := errors.New("no stable release")
	ambiguousRelease := errors.New("ambiguous release")
	assetNotFound := errors.New("asset not found")
	ambiguousAsset := errors.New("ambiguous asset")
	errs := Errors{
		NoStableRelease:  &noStableRelease,
		AmbiguousRelease: &ambiguousRelease,
		AssetNotFound:    &assetNotFound,
		AmbiguousAsset:   &ambiguousAsset,
	}
	releases := []github.Release{
		{ID: 1, Tag: "v1.9.9", Assets: []github.Asset{{Name: wanted, State: "uploaded"}}},
		{ID: 2, Tag: "1.10.0+build", Assets: []github.Asset{{Name: "other.tar.gz", State: "uploaded"}, {Name: wanted, State: "new"}, {Name: wanted, State: "uploaded"}}},
		{ID: 3, Tag: "v3.0.0", Draft: true},
		{ID: 4, Tag: "v4.0.0", Prerelease: true},
		{ID: 5, Tag: "v5.0.0-rc.1"},
		{ID: 6, Tag: "v6.0"},
		{ID: 7, Tag: "not-a-version"},
	}
	ties := []github.Release{
		{ID: 8, Tag: "v2.0.0+linux", Assets: []github.Asset{{Name: wanted, State: "uploaded"}}},
		{ID: 9, Tag: "2.0.0+mac", Assets: []github.Asset{{Name: wanted, State: "uploaded"}}},
	}
	reversedTies := []github.Release{ties[1], ties[0]}
	tests := []struct {
		name                  string
		current               string
		releases              []github.Release
		wantLatest, wantAsset string
		wantComparison        int
		wantErr               error
		wantTag               string
	}{
		{
			name: "highest stable upgrade", current: "v1.0.0", releases: releases,
			wantLatest: "1.10.0+build", wantAsset: wanted, wantComparison: -1, wantTag: "1.10.0+build",
		},
		{
			name: "installed prerelease upgrades to stable", current: "v1.10.0-rc.1", releases: releases,
			wantLatest: "1.10.0+build", wantAsset: wanted, wantComparison: -1, wantTag: "1.10.0+build",
		},
		{
			name: "equal precedence", current: "v1.10.0+installed", releases: releases,
			wantLatest: "1.10.0+build",
		},
		{
			name: "ahead", current: "2.0.0", releases: releases,
			wantLatest: "1.10.0+build", wantComparison: 1,
		},
		{
			name: "no stable releases", current: "v1.0.0", releases: releases[2:], wantErr: noStableRelease,
		},
		{
			name: "ambiguous upgrade", current: "v1.0.0", releases: ties, wantErr: ambiguousRelease,
		},
		{
			name: "ambiguous upgrade in reversed order", current: "v1.0.0", releases: reversedTies, wantErr: ambiguousRelease,
		},
		{
			name: "tied latest when equal", current: "v2.0.0", releases: ties,
			wantLatest: "2.0.0+mac",
		},
		{
			name: "tied latest when equal in reversed order", current: "v2.0.0", releases: reversedTies,
			wantLatest: "2.0.0+mac",
		},
		{
			name: "tied latest when ahead", current: "v3.0.0", releases: ties,
			wantLatest: "2.0.0+mac", wantComparison: 1,
		},
		{
			name: "same release repeated", current: "v1.0.0", releases: []github.Release{ties[0], ties[0]},
			wantLatest: "v2.0.0+linux", wantAsset: wanted, wantComparison: -1, wantTag: "v2.0.0+linux",
		},
		{
			name: "lower tie does not block higher upgrade", current: "v1.0.0",
			releases:   []github.Release{ties[0], ties[1], {ID: 10, Tag: "v3.0.0", Assets: ties[0].Assets}},
			wantLatest: "v3.0.0", wantAsset: wanted, wantComparison: -1, wantTag: "v3.0.0",
		},
		{
			name: "missing compatible asset does not fall back", current: "v1.0.0",
			releases: []github.Release{releases[0], {ID: 2, Tag: "v2.0.0", Assets: []github.Asset{{Name: "Skelefoo.tar.gz", State: "uploaded"}, {Name: wanted, State: "new"}}}},
			wantErr:  assetNotFound, wantTag: "v2.0.0",
		},
		{
			name: "ambiguous asset", current: "v1.0.0",
			releases: []github.Release{{ID: 1, Tag: "v2.0.0", Assets: []github.Asset{{Name: wanted, State: "uploaded"}, {Name: wanted, State: "uploaded"}}}},
			wantErr:  ambiguousAsset, wantTag: "v2.0.0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var tags []string
			latest, asset, comparison, err := selectRelease(tt.current, func(tag string) string {
				tags = append(tags, tag)
				return wanted
			}, tt.releases, errs)
			if !errors.Is(err, tt.wantErr) || latest != tt.wantLatest || asset != tt.wantAsset || comparison != tt.wantComparison {
				t.Errorf("selectRelease() = (%q, %q, %d, %v), want (%q, %q, %d, %v)",
					latest, asset, comparison, err, tt.wantLatest, tt.wantAsset, tt.wantComparison, tt.wantErr)
			}
			if tt.wantTag == "" {
				if len(tags) != 0 {
					t.Errorf("AssetName tags = %q, want no calls", tags)
				}
			} else if len(tags) != 1 || tags[0] != tt.wantTag {
				t.Errorf("AssetName tags = %q, want exactly [%q]", tags, tt.wantTag)
			}
		})
	}
}
