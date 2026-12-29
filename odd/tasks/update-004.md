# UPDATE-004 — Administrative update compatibility inspection
Target: v0.4.0. Baseline: v0.3.0 (cd2aea6). One local unit for FOO-UPD-003B.

## Specs

S1. “Mantén íntegramente la compatibilidad con v0.3.0.” Add only `func InspectForUpdate(cfg InspectConfig) (info InstallationInfo, updateCompatible bool, err error)`.
S2. “Implementa la matriz de estados propuesta.” True only for Managed modern records with or without a previous version, even without signed evidence or on Linux. False for Managed legacy, Absent, Inconsistent, every RecoveryRequired (legacy, initial, update, rollback), and errors (zero info, same error identity).
S3. “Mantén esta distinción explícita en GoDoc, README y ejemplos.” Administrative compatibility only: no authorization, authenticity, platform availability or Install success guarantee.
S4. “Reutiliza la clasificación existente.” One observation, share the administrative format predicate with mutation validation. Preserve Inspect, InspectInstallation, InstallationInfo, storage, dependencies and mutation guarantees. Expose no schema numbers.
S5. “Verifica que la consulta no escribe, bloquea, descarga, repara ni modifica instalaciones.” Test the matrix and equivalence of both existing queries with existing fixtures.
S6. “Valida desde un consumidor Go externo temporal utilizando exclusivamente la API pública.” Isolated apidiff against v0.3.0, independent verification before native review, local commit only.

## Tasks

T1 [done] S1–S6 — worker + independent verification; commit: `feat: inspect administrative update compatibility (UPDATE-004)`. Risk: item 3 (shared inspection and mutation validation).

## Log

L1
```text
Apruebo el diagnóstico de compatibilidad
administrativa y autorizo UPDATE-004 —
Administrative update compatibility inspection.

Objetivo de publicación posterior: v0.4.0.

La necesidad procede de la integración real
de SkeleFoo mediante FOO-UPD-003B.

Aprobamos la siguiente incorporación pública:

func InspectForUpdate(
    cfg InspectConfig,
) (info InstallationInfo, updateCompatible bool, err error)

Mantén íntegramente la compatibilidad con v0.3.0.

## Contrato

Implementa la matriz de estados propuesta.

updateCompatible únicamente expresa que el
registro administrativo y el estado observado
son compatibles con una actualización gestionada.

No constituye autorización para modificar,
garantía de autenticidad, disponibilidad de
plataforma ni garantía de éxito de Install.

Mantén esta distinción explícita en GoDoc,
README y ejemplos.

## Implementación

- Reutiliza la clasificación existente.
- Obtén información y compatibilidad desde
  una misma observación del registro.
- Evita lecturas adicionales innecesarias.
- Evita duplicar reglas de compatibilidad
  entre inspección y operaciones mutantes.
- Conserva las identidades de error.
- Mantén Inspect e InspectInstallation.
- No modifiques InstallationInfo.
- No expongas números de esquema.
- No introduzcas dependencias adicionales.
- No modifiques el formato persistente.
- No alteres las garantías de las mutaciones.

## Pruebas

Incluye todos los casos de la matriz propuesta,
especialmente:

- Registro heredado coherente.
- Primera instalación moderna sin PreviousTag.
- Instalación moderna con PreviousTag.
- Instalación ausente.
- Transiciones pendientes.
- Instalación inconsistente.
- Errores de inspección.
- Compatibilidad administrativa sin evidencias
  criptográficas suficientes.
- Compatibilidad administrativa en Linux sin
  disponibilidad de instalación gestionada.

Comprueba la equivalencia de los resultados
existentes de Inspect e InspectInstallation.

Verifica que la consulta no escribe, bloquea,
descarga, repara ni modifica instalaciones.

Valida desde un consumidor Go externo temporal
utilizando exclusivamente la API pública.

Realiza una comprobación puntual con apidiff
frente a v0.3.0 mediante un entorno aislado.

## Ingeniería

Prioriza una única unidad funcional revisable
si el presupuesto efectivo lo permite.

Aplica las lecciones de FOO-ENG-001.

Mantén RDD activo mediante GPUI, verificación
independiente previa y margen de corrección.

Reutiliza fixtures e infraestructura existentes.

Actualiza únicamente la documentación afectada
y el registro ODD correspondiente.

Registra tiempos reales, líneas, tokens,
revisiones y correcciones.

No reinicies UPDATE-ARCH-001.
No reorganices paquetes.
No implementes migraciones ni dry-run completo.
No modifiques SkeleFoo ni otros productos.

Autorizo implementación, pruebas, documentación,
revisión nativa y commits locales aprobados.

Sin push, PR, merge, etiquetas ni releases.

Al finalizar presenta el candidato definitivo,
la compatibilidad verificada y la recomendación
de integración para v0.4.0.

No necesitas solicitar nuevamente aprobación
del diseño salvo que aparezca una incompatibilidad
real o una decisión funcional nueva.
```

L2 FOO-UPD-003B needs a first-update preview without interpreting private records. Reuse one classification and the mutation format predicate; keep final authorization and revalidation separate. No migration or platform probe.
L3 Public tests failed first on the missing function, then passed. Development checks, macOS ARM64 CI markers with and without cgo, and Linux ARM64 inspection and unsupported mutation tests passed. Windows cross-compiled only.
L4 Go 1.27.5, isolated apidiff (x/exp b60be12c2001) vs v0.3.0 with cgo off/on: only InspectForUpdate added. External positional literals and five differential cases passed. Independent verification covered 14 layouts, held locks, unchanged trees and rejection of unsigned recovery. Review and timing evidence belongs to the local delivery report.
