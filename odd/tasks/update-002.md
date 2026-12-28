# UPDATE-002 — Artifact download and integrity verification
Base 655e5f0 · local only · Risk: item 2 (remote origin and file integrity).

## Specs
S1. “UPDATE-002A — Release asset transport.” Exact public stable tag, matching unique uploaded asset and SHA256SUMS from same release, IDs and sizes; never reselect latest. internal/github only. Metadata ≤2 MiB, no redirects. GitHub API octet-stream by asset ID, direct or ≤3 validated HTTPS redirects only to distribution host release-assets.githubusercontent.com, no leaked signed URLs or credentials. Per-instance transport injection, no global mutations. Bound bodies including unknown lengths and report truncation. Preserve context and rate limit identity.
S2. “UPDATE-002B — Artifact download and integrity verification.” Download(ctx context.Context, cfg DownloadConfig) (DownloadedArtifact, error); config Owner, Repository, Tag, AssetName string, MaxBytes int64 (0 defaults to 128 MiB, negative invalid); result Path string, Size int64, SHA256 string. Two minutes total or earlier context. Fetch SHA256SUMS first (64 KiB, records ≤4 KiB, exact 64 hex + two spaces + basename, unique, multiple entries, reject malformed or unsafe). Stream into private exclusive random temp while hashing, check length, digest and close before transfer to caller. No overwrite. On failure return zero, clean up, preserve causes including cleanup. Test with local fixtures including SkeleFoo v0.2.0 format. No extraction, installation, execution, retries or arbitrary URLs.
S3. “Apruebo aplazar Download en Windows.” The ratified platform criteria below supersede any requirement to download on Windows. “Mantener compatibilidad con v0.1.0.” Preserve Check API, errors, semantics and limits. “No presentar la verificación SHA-256 como autenticidad del publicador.” Integrity never authorizes installation or execution. Defer UPDATE-002C entirely.
S4. “Conservar las mediciones de FOO-UPD-001 como referencia.” Document adoption, experimental limits and compare temporary Check vs Check+Download consumers, raw and compressed with default and stripped builds.
S5. “Completar pruebas, documentación y verificaciones aplicables antes de congelar cada candidato.” FOO-ENG-001; independent verification, GPUI only, local commits after controls. No live artifact downloads, global changes, SkeleFoo edits, remote delivery or UPDATE-003.

## Acceptance criteria for UPDATE-002B

- Prioritize macOS ARM64. Keep Linux where private temporary files are supported. Cross-compilation alone does not establish runtime support.
- On Windows, Download returns a zero artifact and an error matching errors.ErrUnsupported before any network or filesystem operation. Windows downloads and ACL validation are deferred to SkeleLab. Check remains portable; both APIs must compile.
- Document fresh exact-tag lookup, mutable assets, integrity only, cleanup ownership and failures, overlapping error identities and deterministic consumer tests without public transport injection.

## Tasks
- T1 S1,S3,S5 · UPDATE-002A · worker → independent verification → native review · completed c8a957b
- T2 S2–S5 · UPDATE-002B · worker → measurements → independent verification → native review · local implementation in this commit (unreleased)

## Log
L1. Approved technical scope and constraints (original decision in Engram).
L2. T1: c8a957b, 641 lines including fixtures. Keep transport and its error contract together; T2 starts at this boundary. Independent context checks passed after preserving concurrent truncation and cancellation. GPUI review-5958066f4a9814fe approved after the HTTP 429 regression fix. Injected transports must provide non-nil response bodies.
L3. T2 keeps the public API, error mapping, fixtures and consumer guidance together. Four temporary Go 1.27.5 darwin/arm64 builds (CGO disabled) measured the incremental cost of using Download and removing its temporary file. Bytes below are for minimal consumers, not SkeleFoo packages or size limits. Compression: gzip -n -9 of the executable.

| Build | Check | Check + Download | Delta | Check gzip | Both gzip | Delta gzip |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Default | 9428370 | 9551586 | 123216 | 5305244 | 5371597 | 66353 |
| -ldflags '-s -w' | 6352210 | 6435970 | 83760 | 2625529 | 2656678 | 31149 |

L4. Windows Download is deferred pending SkeleLab validation of private file ACLs. macOS ARM64 is the priority; retain Linux with the existing file guarantees.
L5. The maintainer ratified the platform criteria and the FOO-UPD-002 consumer contract. Preserve the earlier rejection as terminal history; it is not technical approval.
