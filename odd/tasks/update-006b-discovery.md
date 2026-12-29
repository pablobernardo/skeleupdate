# UPDATE-006B — Asset-aware discovery

## Specs

S1. Preserve Check. Select only strictly newer stable tags in SemVer order,
descending only after establishing absence of the requested asset.

S2. Bound release and asset discovery together. Reject incomplete inventories.

## Tasks

- [x] T1 S1–S2 — Add FindUpdate and exercise pagination and request limits.

## Log

[PR #26](https://github.com/pablobernardo/skeleupdate/pull/26) uses the
[asset listing endpoint](https://docs.github.com/en/rest/releases/assets#list-release-assets)
rather than trusting embedded absence. [Tests](../../find_update_test.go)
cover overlaps, full pages, inconsistent links and connection failure.
Follow-up R1-001: a concurrent deletion can shift results across page
boundaries with no detectable overlap. Discovery is not a snapshot.
