# UPDATE-MAINT-001 / UPDATE-API-001 — Preparation and compatibility
Branch maint/update-maint-001 · local only · README development checks and native macOS CI
Baseline cfe8935 · UPDATE-ARCH-001 option A retained

## Specs

S1. “El recorrido de referencia debe ser el utilizado
realmente por Install y prepareInstallationVersion.” Trace the five helpers and transitive callers in L1.
S2. “Conservar las garantías existentes de seguridad,
  autenticación, permisos, ACL, bloqueo, extracción,
  cancelación y limpieza.” Preserve CI PASS coverage. No public or engine redesign.
S3. “Compara v0.2.0 con el candidato definitivo.” Isolated apidiff and consumer compatibility per L1.
S4. “Aplica verificación independiente antes de la
revisión formal.” Local GPUI, metrics and delivery limits per L1.

## Tasks

- [x] T1 S1,S2,S4 — Use real preparation and extraction; inline; 945d54b.
- [x] T1b S1,S2,S4 — Retire legacy workspace and migrate safety checks; inline; 155a5e1.
- [x] T1c S2,S4 — Pin workspace survival, ACL preservation and unsupported staging; inline; 5ce4707.
- [x] T2 S3,S4 — Compare exported API; inline; candidate 5ce4707, evidence in this document.

## Log

L1
```text
Apruebo las conclusiones de UPDATE-ARCH-001.

Adoptamos la alternativa A para v0.3.0.

Conservamos la organización actual del paquete
público y los paquetes internos existentes.

Aplazamos las extracciones de internal/install,
internal/archive e internal/platform hasta que
exista una necesidad funcional que las justifique,
previsiblemente durante la incorporación de Linux.

No realizaremos reorganizaciones estéticas.

Autorizo continuar con los siguientes incrementos
acotados dentro de esta misma sesión.

## UPDATE-MAINT-001 — Simplificación de preparación

Investiga y corrige el recorrido privado de
preparación utilizado exclusivamente por pruebas.

Además de withPreparedVersion, comprueba el grafo
de llamadas y la utilización efectiva de:

- withPreparationDir
- extractPrepared
- inspectManagedPreparation
- validatePreparationLayout

Comprueba también sus dependencias transitivas.

El recorrido de referencia debe ser el utilizado
realmente por Install y prepareInstallationVersion.

Objetivos:

- Identificar código productivo que únicamente
  permanece alcanzable desde pruebas.
- Eliminar orquestaciones redundantes cuando
  exista evidencia suficiente.
- Trasladar a helpers de pruebas únicamente las
  utilidades que sigan siendo necesarias.
- Priorizar pruebas sobre el recorrido productivo.
- Conservar las garantías existentes de seguridad,
  autenticación, permisos, ACL, bloqueo, extracción,
  cancelación y limpieza.
- Evitar mantener dos implementaciones equivalentes.

Presta especial atención a los marcadores PASS
exigidos actualmente por GitHub Actions.

Algunas comprobaciones dependen expresamente de
TestWithPreparedVersion y TestExtractPrepared.

Si cambian las pruebas, adapta los controles de CI
para acreditar garantías equivalentes o superiores
sobre el recorrido real.

No elimines comprobaciones simplemente para
conseguir una CI satisfactoria.

No elimines funciones compartidas por el motor
productivo actual.

Mide el código eliminado, las pruebas adaptadas
y la reducción neta de complejidad.

Si la simplificación requiere rediseñar el motor
o modificar contratos públicos, detente y presenta
la justificación antes de ampliar el alcance.

## UPDATE-API-001 — Compatibilidad pública

Realiza una comprobación puntual mediante
golang.org/x/exp/apidiff o su herramienta oficial
correspondiente, utilizando una versión identificada
y compatible con nuestro entorno.

Compara v0.2.0 con el candidato definitivo.

Utiliza un entorno temporal aislado, sin modificar
go.mod, go.sum ni instalaciones globales.

Identifica:

- API añadida.
- Posibles incompatibilidades.
- Cambios de firmas y tipos públicos.
- Compatibilidad de los consumidores anteriores.
- Limitaciones de la comprobación estática.

Complementa el resultado con pruebas de consumo
externo cuando sea necesario.

No incorpores apidiff como dependencia permanente
ni modifiques la CI para automatizarlo todavía.

## Ingeniería

Mantén RDD activo y utiliza la integración nativa
de Gentle Shell GPUI.

Estima previamente los presupuestos efectivos y
divide únicamente cuando exista una justificación
funcional o de revisión.

Aplica verificación independiente antes de la
revisión formal.

Mantén las pruebas normales, race detector,
CGO_ENABLED=1 y CGO_ENABLED=0, según corresponda.

Conserva las evidencias de UPDATE-003C y 003D.

Actualiza únicamente la documentación técnica
y ODD directamente afectadas.

Registra tiempos, líneas, tokens, revisiones y
correcciones para FOO-ENG-001.

Autorizo implementación, pruebas, revisión nativa
y commits locales aprobados.

Sin push, PR, merge, etiquetas ni releases.
Sin modificaciones de otros productos.
Sin nuevas funcionalidades.
Sin cambios de configuración global.

Al finalizar, presenta la valoración definitiva
de preparación para v0.3.0 y los únicos pendientes
que realmente impidan su publicación.
```

L2 FOO-ENG-001: 07:50:24–07:58:42 UTC. +221/-108. Independent native 26/26 and wrong-key refusal unchanged. GPUI review-0c075d41ab8f4704 approved, 4 runs, 49,819 tokens, 67.32 s, no corrections. Follow up R2-001 and R3-001 in workspace tests.

L3 FOO-ENG-001: 07:58:42–08:05:26 UTC. +70/-214. Independent native 26+2, race and local workflow passed. GPUI review-b3b851f7c26a95fc approved, 4 runs, 50,970 tokens, 81.97 s, no corrections. Separate test slice for R3-001 through R3-003; no delivery authorized.

L4 FOO-ENG-001: 08:05:26–08:09:14 UTC. +49/-7. Independent 11+1 focused passes. GPUI review-6f5770ae12fbe3cf approved, 3 runs, 21,894 tokens, 51.78 s, no findings or corrections. Three local review slices: 329/284/56 lines; 122,683 review tokens, 201.06 s coordinator time. All five advisories addressed in subsequent slices.

L5 UPDATE-API-001: Go 1.27.5 darwin/arm64, CGO 0 and 1, isolated golang.org/x/exp/cmd/apidiff@v0.0.0-20261221221335-b60be12c2001. v0.2.0 vs 5ce4707 (468881c): identical reports, zero incompatible changes. Added Inspect, InspectInstallation, Install, Recover, Rollback; InspectConfig, InstallationInfo, InstallationStatus, InstallConfig; Absent, Managed, RecoveryRequired, Inconsistent; ErrRollbackUnavailable. Original external examples compiled; invalid-config and zero-result probes passed on both revisions for Check and both downloads. Static comparison does not certify runtime semantics, other targets or stored records. No module changes.

L6 Native workflow: 607 PASS (one expected crash-child skip), 439 without cgo, required 26+2, race and development checks passed. Hosted CI not run. Removed six test-only production functions (including validatePreparedExecutable); retained validatePreparedMachO and shared physical checks. Root production −192 lines, tests +41 across five files. Lexical decision markers (if/for/case/&&/||, excluding line comments) 707→660 production, 805→809 tests; not cyclomatic complexity.
