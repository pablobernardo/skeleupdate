# UPDATE-006A — Exact upgrade authorization

## Specs

S1. Bind approval to the exact active and destination tags without changing
Install's ability to enroll. Reject a stale source before transfer or staging.

S2. Preserve authenticated publication, offline recovery and explicit rollback.

## Tasks

- [x] T1 S1–S2 — Add Update and exercise refusal, contention and interruption.

## Log

[PR #25](https://github.com/pablobernardo/skeleupdate/pull/25) checks the source
under the existing lock. Tag equality is not a generation check (ABA).
[Tests](../../update_darwin_arm64_test.go) cover unchanged state and no HTTP
on stale approval. Follow-up R3-001: test a returned layout error after
authorized publication, distinct from a pre-transition refusal.
