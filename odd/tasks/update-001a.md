# UPDATE-001A — Package organization

[Task index](README.md) · **Completed**

## Specs

- S1. Keep the public package at the module root. Put the contract in
  `types.go`, orchestration in `check.go` and SemVer selection in `selection.go`.
- S2. Move release transport, pagination, response limits and JSON decoding
  to `internal/github`. Keep tests with the implementation. Only the root
  package may depend on the internal package, not the reverse.
- S3. Preserve the public API, error identity, behavior, Go 1.27.5 and the
  dependency set. Do not introduce provider interfaces or duplicate models.

## Tasks

- T1 (S1–S2): Separate the public contract and GitHub implementation.
- T2 (S3): Compare API and behavior against `fa387e0` and validate SkeleFoo.

## Log

- The GitHub adapter owns the wire format. Selection uses decoded release
  data and remains independent of HTTP and JSON.
- All 72 test results matched the baseline. An external consumer reproduced
  the same statuses and errors, including rate limits via `errors.Is`.
- A separate consumer resolved the published module without a workspace or
  local replacement. It detected SkeleFoo's v0.2.0 macOS ARM64 archive from
  v0.1.0. This was not a permanent integration into SkeleFoo.
