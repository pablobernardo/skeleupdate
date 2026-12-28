# SkeleUpdate

[![Go CI](https://github.com/pablobernardo/skeleupdate/actions/workflows/ci.yml/badge.svg)](https://github.com/pablobernardo/skeleupdate/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pablobernardo/skeleupdate)](https://github.com/pablobernardo/skeleupdate/releases/latest)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/pablobernardo/skeleupdate.svg)](https://pkg.go.dev/github.com/pablobernardo/skeleupdate)

SkeleUpdate is a Go library that compares an installed version with the
highest stable release of a public GitHub repository. For an upgrade, it
checks that the exact asset you expect is listed as uploaded. The optional
`Download` API in the development version verifies the bytes for an exact tag.
Neither API authenticates a publisher or installs anything.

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

## Download and verify an artifact (unreleased)

After a successful `Check` reports `UpdateAvailable`, pass its **original** tag
and asset name to `Download` for the same repository. `Download` looks up
that exact tag again, never the latest release. `Check` does not freeze a
snapshot. Replaced assets can cause failure, or pass if the new artifact
matches the fetched manifest. This API is not part of v0.1.0.

```go
artifact, err := skeleupdate.Download(ctx, skeleupdate.DownloadConfig{
    Owner:      "pablobernardo",
    Repository: "skelefoo",
    Tag:        result.LatestVersion,
    AssetName:  result.AssetName,
})
if err != nil {
    return err
}
defer os.Remove(artifact.Path) // The caller owns cleanup after success.
// artifact.Size and artifact.SHA256 describe the verified bytes.
```

The two-minute total deadline respects an earlier caller deadline.
Cancellation stops waiting for temporary-file setup but cannot interrupt a
blocked filesystem call. A worker attempts late cleanup once the call returns;
errors discovered after `Download` returns cannot be reported.
`MaxBytes` defaults to 128 MiB when zero. `SHA256SUMS` must be uploaded
alongside the artifact, is limited to 64 KiB, and must have unique records
of up to 4 KiB: 64 hexadecimal digits, two spaces, and a basename.
Records use LF; the final LF is optional.

On Windows, `Download` returns an error matching `errors.ErrUnsupported`
before network or file access. `Check` remains available on Windows.

`Download` uses HTTP/1 without connection reuse to avoid automatic retries.
It clones `http.DefaultTransport`, retaining its TLS verification and proxy
settings. If the default is not a non-nil `*http.Transport`, `Download` fails
instead of using a transport with an unknown retry policy. This does not
change `Check`.

After success, handle removal failures according to your cleanup policy.
On failure, `Download` returns a zero artifact and attempts to remove any
partial file. A cleanup error is joined with the original error. Use
`errors.Is` for each relevant cause: a truncated transfer can also report
cancellation.

| Error | Meaning |
| --- | --- |
| `ErrInvalidConfig`, `ErrReleaseNotFound` | Invalid request configuration or the exact tag is unavailable (HTTP 404) |
| `ErrAssetNotFound`, `ErrAmbiguousAsset` | Required uploaded asset missing or duplicated |
| `ErrChecksumNotFound`, `ErrAmbiguousChecksum` | Missing checksum asset or record, or duplicate asset or record |
| `ErrInvalidChecksum`, `ErrChecksumMismatch` | Malformed checksum manifest or artifact bytes do not match |
| `ErrIncompleteDownload`, `ErrDownloadTooLarge` | Truncated response, or bytes exceed the declared size or configured limit |
| `ErrRateLimited`, `context.Canceled`, `context.DeadlineExceeded` | Rate limit, cancellation or expiry of the caller or download deadline |

Also handle network, response and filesystem failures. A matching checksum
[does not authenticate the publisher or authorize use](SECURITY.md).

For offline consumer tests, pass `Check` and `Download` as functions to your
application code and substitute local results or errors in tests. No global
transport changes or new interfaces are needed.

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
