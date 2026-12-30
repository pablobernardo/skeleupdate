# UPDATE-REL-006 — SkeleUpdate v0.6.1

Patch preparation for the [rollback correction](../../CHANGELOG.md#v061).

## Specs

S1. Keep the Go sources and module files identical to the integrated
[architecture revision](https://github.com/pablobernardo/skeleupdate/commit/e412ba7d319f1b03f8d53b70e744c1983f7b05a2).

S2. Verify the merged revision from an independent consumer before tagging.

## Tasks

- [x] T1 S1 — Update the version pin, rollback guidance and release notes.
- [ ] T2 S2 — Check the remote module with and without cgo before publication.

## Log

The patch preserves public declarations and the on-disk format. A mismatched
rollback request must not switch versions even if the caller clears the error
variable. See the [transaction boundary](../../docs/architecture.md#installation-transaction-boundary).
