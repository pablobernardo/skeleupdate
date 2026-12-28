# UPDATE-003A — Read-only installation inspection
Base 57c85dd. First target macOS ARM64. No installation or repair.

## Specs
S1. “API Inspect pequeña e idiomática.” Consumer supplies product, executable, absolute home and launcher. Reserve zero for inconclusive errors. “Una ubicación inaccesible, un error de permisos o una comprobación inconclusa nunca deben interpretarse como Absent.”
S2. “Lectura acotada del registro.” Validate state/installation.json schema, product and safe version tags. No arbitrary paths, trust or permission from state.
S3. “Comprobación estructural de current y launcher.” Require launcher -> absolute home/current/executable, current -> versions/tag and corresponding regular executable. Absent only if home and launcher absent. Managed requires coherent layout. RecoveryRequired only for valid pending transitions with current on either registered side. Other conclusive contradictions including occupied unregistered locations: Inconsistent.
S4. “Managed representa una instalación reconocida y estructuralmente coherente dentro del alcance de Inspect.” Never execution provenance or permission to mutate, activate or run. Revalidate before future mutations. No discovery, network, locking, repair or writes.
S5. “Utilizar exclusivamente instalaciones sintéticas y directorios privados aislados durante las pruebas.” Preserve v0.2.0 APIs and cross-platform builds.

## Tasks
T1 S1–S5 — Implement, test and document Inspect; worker; this commit.
T2 S1–S5 — Independent verification and native review; parent; same candidate.
T3 S5 — Publish branch and PR, check CI; parent; no merge.

## Log
L1. “Implementa exclusivamente la inspección de instalaciones administradas en modo de solo lectura.”
