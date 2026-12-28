# Changelog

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
