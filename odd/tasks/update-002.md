# UPDATE-002 — Artifact download and integrity verification
Base 655e5f0 · local only · Risk: item 2 (remote origin and file integrity).

## Specs
S1. “UPDATE-002A — Release asset transport.” Exact public stable tag, matching unique uploaded asset and SHA256SUMS from same release, IDs and sizes; never reselect latest. internal/github only. Metadata ≤2 MiB, no redirects. GitHub API octet-stream by asset ID, direct or ≤3 validated HTTPS redirects only to distribution host release-assets.githubusercontent.com, no leaked signed URLs or credentials. Per-instance transport injection, no global mutations. Bound bodies including unknown lengths and report truncation. Preserve context and rate limit identity.
S2. “UPDATE-002B — Artifact download and integrity verification.” Download(ctx context.Context, cfg DownloadConfig) (DownloadedArtifact, error); config Owner, Repository, Tag, AssetName string, MaxBytes int64 (0 defaults to 128 MiB, negative invalid); result Path string, Size int64, SHA256 string. Two minutes total or earlier context. Fetch SHA256SUMS first (64 KiB, records ≤4 KiB, exact 64 hex + two spaces + basename, unique, multiple entries, reject malformed or unsafe). Stream into private exclusive random temp while hashing, check length, digest and close before transfer to caller. No overwrite. On failure return zero, clean up, preserve causes including cleanup. Test with local fixtures including SkeleFoo v0.2.0 format. No extraction, installation, execution, retries or arbitrary URLs.
S3. “Mantener compatibilidad con v0.1.0.” Preserve Check API, errors, semantics and limits. “No presentar la verificación SHA-256 como autenticidad del publicador.” Integrity never authorizes installation or execution. Defer UPDATE-002C entirely.
S4. “Conservar las mediciones de FOO-UPD-001 como referencia.” Document adoption, experimental limits and compare temporary Check vs Check+Download consumers, raw and compressed with default and stripped builds.
S5. “Completar pruebas, documentación y verificaciones aplicables antes de congelar cada candidato.” FOO-ENG-001; independent verification, GPUI only, local commits after controls. No live artifact downloads, global changes, SkeleFoo edits, remote delivery or UPDATE-003.

## Tasks
- T1 S1,S3,S5 · UPDATE-002A · worker → independent verification → native review · pending
- T2 S2–S5 · UPDATE-002B · worker → measurements → independent verification → native review · pending

## Log
L1. Approved technical scope and constraints (original decision in Engram).
