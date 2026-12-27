# SkeleUpdate

[![Go CI](https://github.com/pablobernardo/skeleupdate/actions/workflows/ci.yml/badge.svg)](https://github.com/pablobernardo/skeleupdate/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pablobernardo/skeleupdate)](https://github.com/pablobernardo/skeleupdate/releases/tag/v0.1.0)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/pablobernardo/skeleupdate.svg)](https://pkg.go.dev/github.com/pablobernardo/skeleupdate)

SkeleUpdate is a Go library that compares an installed version with the
highest stable release of a public GitHub repository. For an upgrade, it
checks that the exact asset you expect is listed as uploaded. It does not
download, authenticate or install anything.

[Documentation](docs/README.md) · [Security](SECURITY.md) · [Changelog](CHANGELOG.md)

## Install

Use Go 1.27.5 or later. From your Go module, install the published release:

```sh
go get github.com/pablobernardo/skeleupdate@v0.1.0
```

## Check for an update

This example queries SkeleFoo for a macOS ARM64 archive. Supply your own
repository, installed version and asset naming convention. No token is needed.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/pablobernardo/skeleupdate"
)

func main() {
	result, err := skeleupdate.Check(context.Background(), skeleupdate.Config{
		Owner:          "pablobernardo",
		Repository:     "skelefoo",
		CurrentVersion: "v0.1.0",
		AssetName: func(tag string) string {
			return "skelefoo_" + tag + "_darwin_arm64.tar.gz"
		},
	})
	if errors.Is(err, skeleupdate.ErrRateLimited) {
		log.Print("GitHub rate limit reached; check again later")
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	switch result.Status {
	case skeleupdate.UpdateAvailable:
		fmt.Println("Update available:", result.LatestVersion, result.AssetName)
	case skeleupdate.UpToDate:
		fmt.Println("Up to date:", result.CurrentVersion)
	case skeleupdate.Ahead:
		fmt.Println("Installed version is ahead of", result.LatestVersion)
	}
}
```

## Interpret the result

On success, `CurrentVersion` preserves your input and `LatestVersion` is the
original GitHub tag. `Status` compares their SemVer precedence:

| Status | Installed version | Result.AssetName |
| --- | --- | --- |
| `UpdateAvailable` | Older | Exact uploaded name |
| `UpToDate` | Equal | Empty |
| `Ahead` | Newer | Empty |

On failure, `Check` returns a zero `Result`. Zero is not a valid status.
Use `errors.Is` rather than matching error messages.

| Error | Meaning |
| --- | --- |
| `ErrInvalidConfig` | Invalid owner or repository segment, or nil asset selector |
| `ErrInvalidVersion` | Installed version is not a full SemVer |
| `ErrNoStableRelease` | No eligible release |
| `ErrAmbiguousRelease` | Distinct releases tie for the highest upgrade |
| `ErrAssetNotFound` | No uploaded asset matches the expected name |
| `ErrAmbiguousAsset` | Multiple uploaded assets match |
| `ErrRateLimited` | GitHub reported a rate limit |

Handle other errors too, including cancellation, timeouts, network failures
and invalid responses. A failed check does not mean you are up to date.

## Selection and limits

- Use full SemVer with an optional leading `v`. Installed prereleases are
  comparable; `dev` is not. Remote drafts, prereleases and invalid version
  tags are ignored. Publication date and build metadata do not break ties.
- Provide a non-nil `AssetName` callback. Only an unambiguous upgrade calls it,
  with the original tag. Matching is case-sensitive. There is no fallback
  to an older release.
- The GitHub lookup honors context cancellation and shares a ten-second
  deadline across at most five pages of 100 releases, each at most 2 MiB.
  Redirects and inconclusive pagination at the limit are errors.

## Development

Run `go mod download` to populate the module cache, then run:

```sh
export GOTOOLCHAIN=local GOWORK=off
go mod tidy -diff
go mod verify
gofmt -l .
go vet ./...
GOPROXY=off go test ./...
GOPROXY=off go test -race ./...
```

Tests use local HTTP servers. Live release checks are separate from CI.

## Built with Gentle AI

SkeleUpdate is being built with [Gentle AI](https://github.com/Gentleman-Programming/gentle-ai#built-with-gentle-ai).

<a href="https://github.com/Gentleman-Programming/gentle-ai">
  <img width="220" src="https://raw.githubusercontent.com/Gentleman-Programming/gentle-ai/main/docs/assets/brand/built-with-gentle-ai.png" alt="Built with Gentle-AI" />
</a>
