# UPDATE-REL-005 — SkeleUpdate v0.6.0

Release preparation only. This record does not announce publication.

## Specs

S1. Document [authorized updates](update-006a-authorization.md) and
[asset-aware discovery](update-006b-discovery.md) without changing the engine.

S2. Verify additive compatibility with v0.5.0 and exercise the integrated
revision from an independent Go consumer with and without cgo before tagging.

## Tasks

- [x] T1 S1 — Reconcile the guide, examples, security boundaries and task index.
- [x] T2 S2 — Validate the integrated candidate before publication.

## Log

The [operation guide](../../README.md#choose-an-operation) separates
discovery from consent and authenticated installation. The [v0.6.0 release](https://github.com/pablobernardo/skeleupdate/releases/tag/v0.6.0)
preceded the separate [package extraction](https://github.com/pablobernardo/skeleupdate/issues/24).
