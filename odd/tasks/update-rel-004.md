# UPDATE-REL-004 — SkeleUpdate v0.5.0

Release candidate only. No tag or release is part of this candidate.

## Specs

S1. Reconcile documentation with [UPDATE-005](update-005.md): first installation only, independent trust, local inputs, and offline recovery without the source.

S2. Preserve the supported Minisign profile and historical introduction versions. Document the upstream Ed25519 key-generation option without claiming Minisign 2.x interoperability. Keep maintenance follow-ups in UPDATE-005.

S3. Keep the integrated Go code and dependencies unchanged. Final candidate validation includes an independent Go consumer using the exact remote module revision.

## Tasks

- [x] T1 S1–S2 — Reconcile consumer documentation and task index.
- [ ] T2 S3 — Validate the final candidate.

## Log

The [v0.5.0 changelog](../../CHANGELOG.md#v050) describes the candidate. The [signing guide](../../README.md#authenticate-a-release) distinguishes Minisign 2.0.0 and 2.0.1 key generation from CLI interoperability evidence, which covers 0.12 only.
