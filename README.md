# SkeleUpdate

Check public GitHub releases from Go. No Skele executable, token or background
service is required. Discovery neither downloads nor authenticates artifacts.

## Check for an update

Import `github.com/pablobernardo/skeleupdate` in a Go 1.27.5 module.
Before publication use a temporary Go workspace containing both modules.

```go
result, err := skeleupdate.Check(ctx, skeleupdate.Config{
    Owner:          "pablobernardo",
    Repository:     "skelefoo",
    CurrentVersion: "v0.1.0",
    AssetName: func(tag string) string {
        return "skelefoo_" + tag + "_darwin_arm64.tar.gz"
    },
})
if err != nil {
    return err
}
if result.Status == skeleupdate.UpdateAvailable {
    // Present result.LatestVersion and result.AssetName in the consumer.
}
```

A successful result is UpToDate, UpdateAvailable or Ahead. Zero is invalid.
Only upgrades require exactly one uploaded asset with the expected name.
The selector receives the original tag. No older release is substituted.

Versions must be full SemVer with an optional leading v. Local prereleases
are comparable; dev is not. Remote drafts, prereleases and non-version tags
are ignored. The highest stable precedence wins, regardless of publication
date. Build metadata does not break ties. Distinct releases tied for an
upgrade are ambiguous. Comparison uses golang.org/x/mod/semver (BSD-3-Clause).

The GitHub lookup respects the caller's context and a ten-second total
deadline. It reads at most five pages of 100 releases and 2 MiB per page.
Incomplete discovery, rate limits and malformed responses are errors,
not evidence that the installation is current.

## Development

Use Go 1.27.5. Consumers on earlier Go versions must raise their minimum
before depending on this module, including SkeleFoo and SkelePress 4.x.

```sh
export GOTOOLCHAIN=local GOWORK=off
go mod tidy -diff
go mod verify
gofmt -l .
go vet ./...
GOPROXY=off go test ./...
GOPROXY=off go test -race ./...
```

Populate the module cache with `go mod download` before working offline.
Tests use local HTTP servers. Live release checks are separate from CI.

MIT licensed. Versions are independent of consumer releases.

## Built with Gentle AI

SkeleUpdate is being built with [Gentle AI](https://github.com/Gentleman-Programming/gentle-ai#built-with-gentle-ai).

<a href="https://github.com/Gentleman-Programming/gentle-ai">
  <img width="220" src="https://raw.githubusercontent.com/Gentleman-Programming/gentle-ai/main/docs/assets/brand/built-with-gentle-ai.png" alt="Built with Gentle-AI" />
</a>
