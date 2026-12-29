# UPDATE-005 — Authenticated local enrollment

Integrated in [#22](https://github.com/pablobernardo/skeleupdate/pull/22) (`90082e7`). Adds offline first installation to the managed lifecycle.

## Specs

S1. `EnrollLocal(ctx, cfg, tag, directory)` accepts an exact stable tag and the local release archive, `SHA256SUMS`, and `SHA256SUMS.minisig`. Verify the manifest signature with the independently pinned product key, match the exact repository, product and tag, and verify the signed digest for the selected archive. No network or external verification tool.

S2. Require vacant Home and Launcher under the existing installation lock. Reject existing layouts, including legacy and pending installations. Reuse managed preparation, publication and activation without executing the payload or changing the source files.

S3. Retain the verified archive and signing materials with the installation. Recover can reconcile a published pending enrollment offline without the source. Subsequent Install and Rollback use the same policy and retained evidence.

S4. Keep the existing macOS ARM64, cgo and local APFS requirements and the modern prehashed Minisign Ed25519 profile. Bootstrap trust and release selection remain consumer responsibilities. No curl installer, bundled ZIP distribution, installation migration or SkeleFoo integration.

## Tasks

- [x] T1 S1–S4 — Local acquisition and shared managed publication.
- [x] T2 S1–S4 — Synthetic fixture coverage for offline enrollment, refusals, contention, crash recovery without the source, and unsupported builds.

## Maintenance follow-ups

- Stream the bounded local archive to reduce memory use before digest verification.
- Test source substitution between authentication and preparation.
- Bound waits in the contention tests so stalled contenders produce useful diagnostics.

## Log

Local and remote acquisition share one preparation and evidence path. A separate `internal/archive` package is deferred until an independent caller needs it. See the [consumer guide](../../README.md#enroll-from-local-release-materials).
