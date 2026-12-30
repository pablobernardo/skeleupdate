# UPDATE-REL-007 — SkeleUpdate v0.7.0

Release preparation for [offline distribution verification](../../CHANGELOG.md#v070).

## Specs

S1. Keep Go sources and module files identical to the
[integrated implementation](https://github.com/pablobernardo/skeleupdate/pull/34).
Document adoption of both public packages without changing the root contract.

S2. Verify root API compatibility with v0.6.1, the examples, module integrity
and CI on the release revision before tagging. Verify both imports from a
published module in an independent consumer.

## Tasks

- [x] T1 S1 — Prepare the adoption guidance and release notes.
- [ ] T2 S2 — Complete preflight, publish and verify independent consumption.

## Log

The strict distribution API is additive. The root keeps its historical
consumer behavior. See the [contract comparison](../../docs/architecture.md#offline-distribution-contract).
