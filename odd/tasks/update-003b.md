# UPDATE-003B — Private preparation of authenticated versions
Base b74a538. Local commits only. Darwin ARM64 first. Synthetic fixtures only.

## Specs
S1. “Resolver el hallazgo sobre alias externos dirigidos a descendientes de Home.” Reject an in-home launcher parent symlink even via an alias directly to a descendant. “Aislar correctamente la prueba de versiones SemVer incompletas respecto a la validación de current.” Preserve Inspect semantics and add regressions.
S2. “No modificar permisos ni propietarios de directorios preexistentes para hacerlos compatibles.” Validate owners, effective access including inherited ACLs and volume before sensitive writes. Fail closed.
S3. “Exclusión entre operaciones concurrentes.” Revalidate under local exclusion, stage privately on the destination filesystem, clean only owned temporary resources. Preserve active layout and user data on success and failure.
S4. “La preparación destinada a instalación debe exigir autenticidad e integridad.” Bind authorized product/repository/tag/asset/platform/key and bytes extracted using existing authenticated download. No trust in mutable paths, no duplicate downloader, SHA-256 or Minisign implementation.
S5. “Soportar inicialmente el formato de distribución real necesario para SkeleFoo.” Bounded flat gzip USTAR, consumer-defined expected regular files only, validate prepared version without execution.
S6. “Priorizar que la preparación sea un mecanismo interno del futuro Install.” No public API expansion, activation, final install, recovery, rollback or premature schema fields. Preserve v0.2.0 and cross builds. Isolated tests, ephemeral test keys only.

## Tasks
T1 S1,S6 — Inspection regression fixes; worker; local fix commit.
T2 S2,S3,S6 — Trusted private workspace and exclusion; worker; local feature unit(s).
T3 S4,S5,S6 — Authenticated bounded extraction; worker; local feature unit(s).
T4 S2–S6 — Integrated preparation, failure evidence and design notes; worker; local feature unit.

## Log
L1. “Preparar una versión autenticada dentro de un entorno privado y controlado, preservando íntegramente la instalación activa y los datos del usuario.”
