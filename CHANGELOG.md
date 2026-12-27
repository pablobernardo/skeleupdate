# Changelog

## [v0.1.0](https://github.com/pablobernardo/skeleupdate/releases/tag/v0.1.0) — 2026-12-27

First public release. Requires Go 1.27.5 or later.

- Compare an installed version with the highest stable public GitHub release.
- Match one exact uploaded asset for an upgrade, without falling back.
- Handle typed results and identifiable errors, including rate limits.
- Cancel discovery through a context. Requests have time, page and size limits.

This release checks metadata only. See [Security](SECURITY.md).
