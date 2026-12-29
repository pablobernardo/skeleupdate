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
- [ ] T1c S2,S4 — Pin workspace survival, ACL preservation and unsupported staging; inline; pending.
- [ ] T2 S3,S4 — Compare exported API, record evidence; inline; pending.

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
