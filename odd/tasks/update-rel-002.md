# UPDATE-REL-002 — Prepare SkeleUpdate v0.3.0
Branch docs/update-rel-002 · one documentation PR after maintenance integration
Checks: Go CI on Ubuntu and native macOS ARM64, isolated Go consumer

## Specs

S1. “Preserva los cuatro commits originales mediante
merge commit.” Verify exact trees, both runners and all named PASS results in L1.
S2. “Realiza una conciliación documental proporcionada,
sin crear documentación redundante.” Cover the operations and boundaries in L1.
S3. “Comprueba que los cambios documentales no alteran
el código productivo aprobado.” Integrate the reviewed candidate with CI.
S4. “Valida desde un consumidor Go temporal independiente
el candidato integrado mediante su commit exacto,
sin depender de replace locales ni del checkout
de desarrollo.” Report FOO-ENG-001 metrics and proposed English release notes.
S5. “NO crees todavía la etiqueta v0.3.0.
NO publiques todavía la GitHub Release.”

## Tasks

- [x] T1 S1 — Integrate maintenance; inline; 2a778fa.
- [x] T2 S2,S5 — Reconcile release documentation; inline; this documentation commit.
- [ ] T3 S3,S5 — Integrate documentation and verify identity; inline; pending.
- [ ] T4 S4,S5 — Validate remote module and report; inline; pending.

## Log

L1
```text
Apruebo los resultados de UPDATE-MAINT-001 y
UPDATE-API-001.

Considero cerrada la fase de desarrollo funcional
y simplificación arquitectónica previa a v0.3.0.

Autorizo continuar con las siguientes fases.

## Fase A — Integración remota

Rama: maint/update-maint-001
HEAD: 7feb69c71637364d6cad971afddb234655ad409d
Tree: 0daa68e1b4a72c428a9b8e1b5adaff4a534c654e

Autorizo push, creación de PR, seguimiento de CI
y merge.

Prioriza una única PR si el presupuesto efectivo
de GPUI lo permite.

Preserva los cuatro commits originales mediante
merge commit.

Comprueba la equivalencia exacta de los árboles
aprobados e integrados.

Verifica la CI remota de Ubuntu y macOS ARM64,
incluyendo los resultados PASS efectivos de los
26 controles con CGO y los 2 sin CGO.

Presta especial atención a los tres marcadores
modificados durante UPDATE-MAINT-001.

Confirma main local y remoto sincronizados y
el árbol de trabajo limpio.

## Fase B — UPDATE-REL-002

Prepara el candidato de publicación de
SkeleUpdate v0.3.0.

Realiza una conciliación documental proporcionada,
sin crear documentación redundante.

Revisa únicamente cuando corresponda:

- README.md.
- CHANGELOG.md.
- SECURITY.md.
- Documentación de arquitectura y roadmap.
- Ejemplos públicos de Go.
- Índice y tareas ODD.
- Referencias de versiones y plataformas.

Documenta claramente las nuevas operaciones:

- Inspect.
- InspectInstallation.
- Install.
- Recover.
- Rollback.

Incluye ejemplos mínimos y compilables de consumo
cuando aporten valor.

Precisa especialmente:

- Instalación gestionada sobre macOS ARM64.
- Requisitos de APFS y CGO.
- Política de confianza del consumidor.
- Autenticación mediante Minisign.
- Recuperación offline.
- Rollback explícito y reversible.
- Responsabilidad sobre configuración y datos.
- Necesidad de inspeccionar el estado antes de
  reintentar operaciones con posibles efectos
  visibles tras un error.
- Alcance descriptivo de una futura experiencia
  de dry-run.
- Limitaciones realmente existentes.

No atribuyas a la biblioteca garantías que no
hayan sido demostradas.

Distingue las interrupciones de procesos mediante
SIGKILL de la pérdida de alimentación.

No presentes como completadas la integración
administrada de SkeleFoo, la migración de
instalaciones existentes, el instalador curl
ni el soporte funcional de Linux y Windows.

Mantén el reconocimiento existente de Gentle AI.

## Fase C — Validación del candidato

Autoriza los commits documentales necesarios,
push, PR, revisión, CI e integración en main
del candidato de publicación.

Reutiliza las evidencias válidas existentes.

Comprueba que los cambios documentales no alteran
el código productivo aprobado.

Valida desde un consumidor Go temporal independiente
el candidato integrado mediante su commit exacto,
sin depender de replace locales ni del checkout
de desarrollo.

Comprueba la compilación y utilización de la API
pública con los requisitos de plataforma aplicables.

No repitas apidiff si la superficie pública
permanece idéntica al candidato ya verificado.

Prepara las notas de publicación en inglés.

## Ingeniería

Mantén RDD activo mediante GPUI.

Aprovecha las aprobaciones existentes cuando
el protocolo lo permita.

Evita revisiones acumulativas innecesarias.

Registra las métricas de integración y preparación
para FOO-ENG-001.

No incorpores funcionalidades, dependencias,
refactorizaciones ni automatizaciones adicionales.

No modifiques otros productos ni configuraciones
globales.

## Autorización pendiente

NO crees todavía la etiqueta v0.3.0.
NO publiques todavía la GitHub Release.

Al finalizar presenta:

- Commit y árbol definitivos del candidato.
- Estado de CI.
- Validación del consumidor externo.
- Notas de publicación propuestas.
- Limitaciones residuales.
- Métricas finales.
- Recomendación GO / NO-GO.

Deja exclusivamente pendiente mi autorización
expresa para publicar v0.3.0.
```

L2 FOO-ENG-001: 08:34:23 UTC start. #18 merged 08:37:50 UTC, +335/-318, four original commits preserved. GPUI review-9cb82c4db941259b approved committed range, 4 runs, 81,458 tokens, 77.57 s, one advisory about explicit staged evidence assertions, no corrections.

L3 #18 push 52483058750, PR 52483081182 and main 52483290712 passed all six jobs and 26+2 named native checks per run. Preview, approved and merged trees equal 0daa68e1b4a72c428a9b8e1b5adaff4a534c654e.

L4 No Go, module or CI changes. Existing ExampleInstall and ExampleRollback cover the five operations. Reuse UPDATE-API-001; no apidiff rerun. Integration and exact-commit consumer results follow this pre-merge snapshot in the release handoff.
