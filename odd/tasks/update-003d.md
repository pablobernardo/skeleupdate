# UPDATE-003D — Explicit rollback and version inspection
Base 3505646 · macOS ARM64 · local only

## Specs

S1. “Reutiliza la inspección existente, conserva la
compatibilidad y evita duplicar validaciones.” “La información consultada será descriptiva.”
S2. “Comprueba la compatibilidad del esquema 2 y el
rechazo seguro de estados de transición que una
implementación anterior no pueda interpretar.”
S3. “Autorización explícita mediante fromTag y toTag.” “Segundo rollback reversible mediante una nueva
  autorización explícita.” “Toda mutación deberá revalidar las identidades
efectivas bajo bloqueo.”
S4. “Recuperación que conserva la versión activa si
  todavía no se ha sustituido current.” “La recuperación debe continuar funcionando offline.”
S5. “Mantén las garantías criptográficas y físicas
existentes.” “La versión anterior debe reverificarse mediante
  sus evidencias criptográficas y la política de
  confianza vigente.” “No ejecutar automáticamente ningún artefacto.”
S6. “Valida desde un consumidor Go externo temporal
utilizando exclusivamente la API pública.”

1. Instalación de A.
2. Actualización a B.
3. Reinicio del consumidor.
4. Consulta de las versiones mediante API pública.
5. Rollback explícito a A.
6. Nueva solicitud de actualización a B cuando
   B permanece conservada.
7. Actualización posterior a una versión C.
8. Rollback desde C hacia la versión correspondiente.

Comprueba que el consumidor puede resolver estos
escenarios sin conocer el formato del registro ni
la estructura privada de almacenamiento.


S7. “Documenta claramente las diferencias entre
actualización, recuperación y rollback.” “La compatibilidad de datos, migraciones y autorización
  funcional corresponden al consumidor.”
S8. “Completa también la cobertura pendiente de
update_staged y update_intent mediante interrupciones
directas del recorrido de producción.” “Interrupciones durante el rollback.” “Operaciones concurrentes.” “Evidencias ausentes, alteradas o no autorizadas.” “Ausencia de versión anterior.” “Conservación de la instalación válida ante errores.”
S9. “Mantén la cobertura CI nativa macOS ARM64,
CGO_ENABLED=1 y el comportamiento compatible
con CGO_ENABLED=0.” “Utiliza artefactos, claves e instalaciones sintéticas
aisladas.”
S10. “No introduzcas funcionalidades de migración de
datos, políticas generales de retención, nuevas
dependencias ni reorganizaciones arquitectónicas.” “Sin push, PR, merge, tags ni releases.
Sin modificaciones de otros productos.”

### Approved transition rules

InspectInstallation(cfg InspectConfig) (InstallationInfo, error) reports Status, ActiveTag (confirmed), PreviousTag. Inspect delegates. No tags for absent or inconsistent layouts. No mutation authority.
Rollback(ctx, cfg, fromTag, toTag) requires exact active and previous under lock; unavailable or stale pairs return ErrRollbackUnavailable. No downloads. A retained version is never overwritten by Install; returning to it requires explicit reverse authorization.
Schema 2 optional rollback:true requires active and previous, no pending update. Old readers must fail closed. Before intent: no change. Intent + current at source: Recover cancels. Intent + current at destination: Recover confirms. Confirmation swaps tags and preserves both proofs. Contradictions or insufficient evidence: refuse and preserve. No data migration.

## Tasks

- [x] T1 S1,S2,S9 — Version query, rollback intent and legacy inspection; worker; 8d86b8e.
- [x] T2 S2–S5,S8,S9 — Locked exchange and offline reconciliation; worker; 513c774.
- [x] T3 S1,S3–S7,S9 — Public rollback, consumer lifecycle and documentation; worker; 6d25bf4.
- [x] T4 S1–S10 — Production interruptions, concurrency, CI and external consumer verification; worker + parent; 9a587bc.

## Log

L1

```text
Apruebo UPDATE-003D con las tres decisiones de
producto propuestas:

- Autorización explícita mediante fromTag y toTag.
- Segundo rollback reversible mediante una nueva
  autorización explícita.
- Recuperación que conserva la versión activa si
  todavía no se ha sustituido current.

Apruebo también la reutilización del motor existente,
las cuatro unidades funcionales y el alcance de
implementación, pruebas, documentación, verificación
independiente, revisión nativa y commits locales.

Antes de comenzar, incorpora una consideración
adicional sobre la experiencia del consumidor.

Actualmente Inspect devuelve InstallationStatus,
pero Rollback necesita conocer fromTag y toTag.

¿Cómo puede un consumidor obtener la versión activa
confirmada y la versión anterior mediante la API
pública después de reiniciar el proceso?

Quiero evitar que SkeleFoo, SkelePress y futuros
consumidores tengan que:

- Interpretar installation.json.
- Inspeccionar directamente la estructura interna.
- Reconstruir versiones mediante enlaces.
- Mantener un historial propio de instalaciones.

Evalúa e implementa la solución pública mínima
necesaria para consultar esta información.

Considera una estructura InstallationInfo o una
alternativa más sencilla e idiomática.

Reutiliza la inspección existente, conserva la
compatibilidad y evita duplicar validaciones.

La información consultada será descriptiva.
Toda mutación deberá revalidar las identidades
efectivas bajo bloqueo.

Incluye también estos escenarios de aceptación:

1. Instalación de A.
2. Actualización a B.
3. Reinicio del consumidor.
4. Consulta de las versiones mediante API pública.
5. Rollback explícito a A.
6. Nueva solicitud de actualización a B cuando
   B permanece conservada.
7. Actualización posterior a una versión C.
8. Rollback desde C hacia la versión correspondiente.

Comprueba que el consumidor puede resolver estos
escenarios sin conocer el formato del registro ni
la estructura privada de almacenamiento.

Documenta claramente las diferencias entre
actualización, recuperación y rollback.

Comprueba la compatibilidad del esquema 2 y el
rechazo seguro de estados de transición que una
implementación anterior no pueda interpretar.

Mantén las garantías criptográficas y físicas
existentes.

No introduzcas funcionalidades de migración de
datos, políticas generales de retención, nuevas
dependencias ni reorganizaciones arquitectónicas.

Ajusta las estimaciones y presupuestos efectivos
antes de congelar cada candidato.

Conserva las prácticas de revisión y medición
aplicadas satisfactoriamente en UPDATE-003C.

Puedes proceder autónomamente con la implementación
y los commits locales aprobados.

Consulta únicamente si aparece una decisión de
producto adicional relevante o un bloqueo real.

Sin push, PR, merge, tags ni releases.
Sin modificaciones de otros productos.
```

T1 slice 8d86b8e tree 82b56f75 +390/-65 (160 spec), 19:05:05–19:16:52 UTC. Independent signed baseline and candidate 106/135 PASS entries; old reader rejects both sides without mutation. GPUI review-60faabf7150de2c1 approved, 4 runs 61009 tokens 63.66s, no corrections. Replace interim mutation guard test with native signed controls in T2.

T2 slice 513c774 tree d753134b +509/-102 through 20:02:20 UTC including interruption and worker timeout. Independent verification found two error ordering regressions: versions directory checked too late, Install validating proofs before rejecting intent. Eight regression cases red then green before freeze. Race suite passed after initial timeout. GPUI review-ef9272d02c3491b1 approved 4 runs 61644 tokens 60.78s no corrections. T4 to exercise concurrent pair and real rollback interruption boundaries.

T3 slice 6d25bf4 tree a7b6381a +262/-59 through 20:12:35 UTC. S6 verified early in a separate Go module: six subprocesses, both routes, static policy only after restart, zero offline dial attempts after scratch mode fix. All eight T2 regression controls independently passed. GPUI review-0fba8f2dd5c655be approved 4 runs 53559 tokens 42.70s no corrections.

T4 slice 9a587bc tree 9244181d +285/-100 through 20:24:10 UTC. Independent S1–S10 verification passed locally, including four public-path SIGKILL boundaries, offline recovery twice, contention and stale retry. Native gates 26+2 (previously 17+2); hosted CI not run. GPUI review-6e00a436efbbc899 approved 4 runs 55347 tokens 62.46s no corrections. Advisory R3-001: shared ten-second test deadline may affect slow runners. No power-loss claim.

Four local units: +1319/-199 against 3505646, 79m05s elapsed including interruption. Four approvals, 16 runs, 231559 review tokens, no formal corrections or maintenance interventions. Reassess installation engine organization before v0.3.0. No publication.
