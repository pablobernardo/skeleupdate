# Changelog

## v0.7.0

- The new [`release` package](README.md#validate-release-materials-offline)
  parses strict `SHA256SUMS` manifests, formats the `skeleupdate-v1` trusted
  comment, and verifies the original manifest bytes and exact release identity
  offline with Minisign and a pinned public key. It neither signs manifests
  nor checks local files.
- The root APIs and their historical manifest and tag handling are unchanged.
  No new dependencies.

## v0.6.1

- `Rollback` now rejects a mismatched version pair even if the caller has
  reassigned `ErrRollbackUnavailable` to `nil`. In v0.6.0, that configuration
  could switch the recorded pair and return success. The installation now
  remains unchanged and `Rollback` returns a non-nil error. Leave exported
  error variables unchanged and use `errors.Is` to check them.

- The [installation engine](docs/architecture.md#installation-transaction-boundary)
  now keeps validation, publication and activation under one transaction
  with simpler internal contracts. Public APIs, dependencies, supported
  platforms and installation records are unchanged.

## v0.6.0

- [FindUpdate](README.md#find-the-highest-newer-release-with-an-asset) returns
  the highest newer stable tag with the requested uploaded asset. An incomplete
  inventory is not proof of absence. `Check` still examines the highest stable
  release without choosing an older candidate.
- [Update](README.md#install-and-recover-a-managed-installation) binds an upgrade
  to the approved source and target tags. It never enrolls an absent installation.
  Use `errors.Is` with `ErrActiveChanged`, `ErrUpdateUnavailable` and, for
  discovery, `ErrIncompleteDiscovery`.

Existing APIs, dependencies and installation records are unchanged.
See [Choose an operation](README.md#choose-an-operation).

## v0.5.0

Adds [`EnrollLocal`](README.md#enroll-from-local-release-materials) for an
authenticated first installation on macOS ARM64 with cgo and local APFS.
Supply the exact stable tag, the release archive, signed checksum manifest
and an independently pinned product key. Enrollment makes no network requests,
refuses existing installations and never executes the payload. Offline recovery
uses retained evidence and does not need the original files.

## v0.4.0

Adds `InspectForUpdate` for read-only update previews. It reports whether
an observed layout is administratively compatible with a managed update.
It does not verify authenticity, indicate whether `Install` is supported on
the platform, authorize changes, or guarantee installation success. See the
[managed inspection guide](README.md#inspect-a-managed-installation).

## v0.3.0

Adds managed updates without changing the existing discovery and download APIs.

- `Inspect` reports layout status on macOS and Linux. `InspectInstallation`
  also reports confirmed and retained tags. Neither authorizes a change.
- `Install` enrolls an absent installation or upgrades a managed one to a
  strictly newer stable tag using a consumer-pinned Minisign key.
- `Recover` reconciles a recorded transition offline. `Rollback` requires
  explicit approval of the exact active and previous tags. Reversing the
  exchange requires new approval. Both reverify retained evidence offline.

Mutations require macOS ARM64 with cgo and a writable local APFS volume
with ownership enabled. Inspect before retrying after errors: a change may
already be visible. The consumer owns configuration, trust, backups and data
compatibility. See the [examples](example_test.go) and
[security boundary](SECURITY.md#managed-installation-boundary).

## v0.2.0

Requires Go 1.27.5 or later. Choose the operation that matches your trust policy:

- `Check` discovers stable releases and selects an uploaded asset without downloading it.
- `Download` streams an artifact to a private temporary file and requires a matching SHA-256 digest from the same release. It does not authenticate the publisher.
- `DownloadAuthenticated` also requires a modern prehashed Minisign Ed25519 signature from an independently pinned product key. It checks the signed repository, product and exact tag before requesting the artifact. It never falls back to `Download`.

Both downloads are unavailable on Windows. The caller owns cleanup. A signature does not establish freshness, prove the content is safe or authorize execution. No operation installs software.

See [Security](SECURITY.md) for trust and recovery and [GitHub Releases](https://github.com/pablobernardo/skeleupdate/releases) for availability.

## [v0.1.0](https://github.com/pablobernardo/skeleupdate/releases/tag/v0.1.0) — 2026-12-27

First public release. Requires Go 1.27.5 or later.

- Compare an installed version with the highest stable public GitHub release.
- Match one exact uploaded asset for an upgrade, without falling back.
- Handle typed results and identifiable errors, including rate limits.
- Cancel discovery through a context. Requests have time, page and size limits.

This release checks metadata only. See [Security](SECURITY.md).
