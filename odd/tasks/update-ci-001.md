# UPDATE-CI-001 — Native macOS ARM64 coverage
Base 24b65e4. Workflow, tests and documentation only.

## Specs
S1. “Mantener el job actual de Ubuntu.” Add one macos-15 job with the same Go 1.27.5, local toolchain, workspace off, SHA pins, read-only permissions and no persisted credentials. Verify native Darwin ARM64, compiler and SDK.
S2. “Con CGO_ENABLED=1:” Run vet, full offline tests and race. Require visible execution evidence for ACL, APFS, preparation, extraction and Mach-O.
S3. “Con CGO_ENABLED=0, dentro del mismo job:” Build, run applicable offline tests and explicitly check errors.ErrUnsupported at the ACL-dependent preparation boundary. Preserve compatible operations. “No ejecutar el detector de carreras sin CGO.”
S4. “No modificar el código de producción.” No new infrastructure or broad skips. Explain build policy, runtime requirements, CI and remaining local validation.

## Tasks
T1 S1–S4 — Native workflow, no-cgo regression and documentation; worker; this commit.
T2 S1–S4 — Independent verification and native review; parent; same tree.
T3 S1–S4 — PR, verify native evidence before merge, check main and hand off; parent.

## Log
L1. “Garantizar que las funcionalidades específicas de Darwin ARM64 incorporadas en UPDATE-003A/B se ejecutan realmente en GitHub Actions.”
