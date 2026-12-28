# UPDATE-003C — Initial installation, activation and recovery
Base 697a96d · macOS ARM64 · local only

## Specs

S1. “Registro explícito por instalación.” “current como referencia activa efectiva.” “Conservación de la versión anterior.” “No almacenar claves privadas ni aceptar nuevas raíces de confianza derivadas del registro.”
S2. “Creación exclusiva de una instalación inicial.” “Preservar directorios compartidos, configuraciones,
datos, recursos y archivos ajenos al instalador.”
S3. “Garantizar la vinculación entre producto, repositorio,
tag, plataforma, artefacto, clave autorizada y contenido
efectivo instalado.” “No ejecutar automáticamente los binarios preparados.”
S4. “Activación mediante current.” “Launcher estable.” “Revalidación antes de modificar el estado.”
S5. “La recuperación debe ser determinista e idempotente
cuando exista evidencia suficiente.” “Ante situaciones ambiguas, impedir modificaciones
destructivas y conservar las evidencias necesarias.”
S6. “Mantener la API pública mínima e idiomática.” “Inspect.” “Install.” “Recover.”
S7. “Utilizar exclusivamente instalaciones sintéticas,
artefactos autenticados con claves efímeras y
directorios privados aislados.” “Preservar las comprobaciones explícitas de ejecución
de casos críticos incorporadas en UPDATE-CI-001.”
S8. “Al finalizar UPDATE-003C, realiza una reevaluación
arquitectónica breve basada en las dependencias reales
resultantes.” “Registrar tiempos, líneas, revisiones, correcciones,
tokens e intervenciones disponibles.”

S9. “Apruebo la opción 1: reverificación criptográfica sin red.

Recover debe poder funcionar sin acceso a Internet,
GitHub, servicios externos ni herramientas adicionales
instaladas por el usuario.

Reutiliza el mecanismo Minisign existente y conserva
localmente la evidencia autenticada mínima necesaria.

Ten en cuenta que SHA256SUMS autentica el archivo
distribuido y no directamente los archivos extraídos.

Garantiza una vinculación verificable entre el material
firmado y los bytes efectivos que se pretenden reactivar.

No considerar suficiente un hash almacenado únicamente
en installation.json.

No aceptar claves públicas procedentes exclusivamente
del registro local que se pretende verificar.

Prioriza la solución más sencilla que preserve estas
garantías, evaluando el coste de almacenamiento de
conservar el artefacto original autenticado cuando
resulte necesario.

Limita la conservación de evidencias a las versiones
necesarias para activación, recuperación y futuro
rollback.

Si falta evidencia suficiente, rechaza la reautorización
de forma segura, preservando las versiones y los datos
existentes.

No realizar descargas automáticas durante Recover.

Mantén la separación entre recuperación de una
transacción interrumpida y rollback explícito.

Continúa con UPDATE-003C.”

### Transition contract (before writes)

| Interruption | Visible state | Reconciliation under exclusion |
| --- | --- | --- |
| Initial private sibling before exclusive Home publication | Absent | Retry fresh; never adopt leftovers |
| Initial Home published with pending B and current B, before/during launcher | Launcher absent or exact | Reverify B, exclusively create if absent, confirm B |
| Update before pending, including private staging | A confirmed | Leave A; no adoption |
| Pending B before exclusive version publication | A current, B absent | Reverify A and retained previous, cancel intent; preserve staging |
| B published before current replacement | A current, B present | Reverify registered contents; finish authorized pending switch to B |
| After atomic current replacement before confirmation | B current, A confirmed | Reverify B and A; confirm B with previous A |
| After confirmation or during cleanup | B confirmed | Validate, no switch; only owned obsolete evidence eligible for cleanup |
| Contradiction, missing required evidence or foreign launcher | Ambiguous | Refuse mutation; preserve evidence and user data |

## Tasks

- [x] T1 S1,S3,S5,S7 — Record, inspection and transition contract; worker; d3ddc8f.
- [x] T2 S2,S3,S7,S9 — Exclusive enrollment and authenticated publication; worker; 936bc84, c6731bb.
- [x] T3 S1,S4,S7 — Activation and stable launcher; worker; b5e4493.
- [x] T4 S3,S5,S6,S7,S9 — Recovery and public operations; worker; 46917ff.
- [x] T5 S1–S9 — Crash/concurrency evidence, docs, CI and architecture check; worker + parent; this commit.

## Log

L1

```text
Acepto la evaluación arquitectónica y la recomendación
de mantener la alternativa A con evolución progresiva
hacia B.

No realizaremos una refactorización independiente
antes de UPDATE-003C.

Autorizo comenzar UPDATE-003C.

## 1. Objetivo funcional

Implementar instalación inicial, publicación de
versiones preparadas, activación controlada y
recuperación ante interrupciones.

El objetivo es disponer de un motor compartido que
permita instalar inicialmente un producto y actualizar
posteriormente una instalación administrada.

Primer consumidor: SkeleFoo.
Primera plataforma: macOS ARM64.

Baseline esperado:

- main: 697a96d.
- Árbol: 5af3a524.
- Go 1.27.5.
- CI nativa Ubuntu y macOS ARM64.
- UPDATE-003A y UPDATE-003B integrados.

Reutiliza la investigación y las evidencias recuperadas
en esta sesión.

No necesitamos otra investigación arquitectónica general.

## 2. Organización interna

Apruebo la evolución progresiva de la estructura.

Cada responsabilidad nueva deberá tener una ubicación
cohesionada y justificada.

Mantener en la raíz:

- Contrato público.
- Coordinación principal.
- Operaciones públicas.
- Garantías que dependan de representaciones privadas
  del paquete.

Evaluar durante la implementación si aparecen fronteras
naturales para paquetes internos, especialmente:

- internal/installation.
- internal/archive.

No crear paquetes exclusivamente para reducir la
cantidad de archivos visibles en la raíz.

Tampoco concentrar nuevas responsabilidades independientes
en archivos existentes por comodidad.

Evitar dependencias circulares, interfaces especulativas,
duplicación de tipos y abstracciones genéricas del
sistema de archivos.

No combinar una reorganización masiva con cambios
funcionales de seguridad.

Al finalizar UPDATE-003C, realiza una reevaluación
arquitectónica breve basada en las dependencias reales
resultantes.

## 3. División funcional orientativa

Propongo estudiar las siguientes unidades revisables:

UPDATE-003C1:
- Contrato de persistencia.
- Evolución mínima del registro.
- Invariantes de instalación.
- Transiciones pendientes y estados recuperables.

UPDATE-003C2:
- Creación exclusiva de una instalación inicial.
- Preparación autenticada de instalaciones nuevas
  y existentes mediante mecanismos compartidos.
- Publicación privada y controlada de versiones.

UPDATE-003C3:
- Activación mediante current.
- Launcher estable.
- Preservación de la versión anterior.
- Actualización controlada del registro.

UPDATE-003C4:
- Recuperación ante interrupciones.
- Reconciliación del registro y estado físico.
- Pruebas de fallos y concurrencia.
- Integración funcional de las operaciones.

Esta división es orientativa.

Puedes modificarla si otra distribución reduce
complejidad, evita implementar estados intermedios
inutilizables o mejora los presupuestos de revisión.

No convertir automáticamente cada unidad en una PR.

## 4. Contrato de instalación

Mantener las decisiones anteriores:

- Registro explícito por instalación.
- current como referencia activa efectiva.
- installation.json como registro administrado.
- Transición pendiente dentro del registro cuando
  resulte suficiente.
- Launcher estable.
- Preparación privada.
- Exclusión entre operaciones incompatibles.
- Revalidación antes de modificar el estado.
- Conservación de la versión anterior.

Evolucionar el esquema únicamente con los campos
necesarios para las garantías actuales y la futura
operación de rollback.

Determinar cómo preservar:

- Identidad del producto.
- Versión activa confirmada.
- Versión anterior.
- Evidencia de procedencia autenticada.
- Integridad del contenido instalado.
- Información necesaria para recuperación.

Evitar múltiples fuentes de verdad independientes.

No almacenar claves privadas ni aceptar nuevas raíces
de confianza derivadas del registro.

## 5. Instalación inicial

Resolver expresamente la diferencia entre:

- Instalación nueva.
- Actualización de instalación administrada.
- Instalación inconsistente.
- Instalación con recuperación pendiente.
- Destino ocupado por archivos ajenos.

La instalación inicial no puede presuponer la existencia
de Home ni de un registro previo.

No interpretar automáticamente cualquier directorio
preexistente como una instalación disponible.

Preservar directorios compartidos, configuraciones,
datos, recursos y archivos ajenos al instalador.

No modificar silenciosamente una instalación portátil,
heredada o gestionada externamente.

No implementar todavía la migración real de SkeleFoo.

## 6. Autenticidad y seguridad

Reutilizar íntegramente las capacidades de UPDATE-002C
y UPDATE-003B.

El flujo normal de instalación deberá exigir autenticidad
e integridad.

Garantizar la vinculación entre producto, repositorio,
tag, plataforma, artefacto, clave autorizada y contenido
efectivo instalado.

No permitir degradación silenciosa a Download.

No tratar una ruta temporal como prueba suficiente
de autenticidad.

Mantener las comprobaciones físicas de propietario,
permisos, ACL, volumen e identidad aplicables.

No ejecutar automáticamente los binarios preparados.

## 7. Activación y recuperación

Distinguir expresamente:

- Atomicidad de visibilidad.
- Persistencia de los cambios.
- Recuperación ante terminación abrupta.
- Límites de las garantías ante pérdida de alimentación.

Define una tabla de transiciones antes de implementar
las operaciones de escritura.

Incluye los puntos de fallo relevantes:

- Antes de publicar la versión.
- Después de publicar la versión.
- Antes y después de registrar una transición.
- Antes de sustituir current.
- Después de sustituir current.
- Antes de confirmar el registro.
- Durante la limpieza.
- Durante la creación del launcher inicial.

La recuperación debe ser determinista e idempotente
cuando exista evidencia suficiente.

Ante situaciones ambiguas, impedir modificaciones
destructivas y conservar las evidencias necesarias.

No eliminar versiones anteriores ni introducir todavía
políticas automáticas de retención.

Preparar las condiciones necesarias para UPDATE-003D
sin implementar aún rollback explícito.

## 8. API pública

Dirección conceptual:

- Inspect.
- Install.
- Recover.

Mantener la API pública mínima e idiomática.

Preservar:

- Check.
- Download.
- DownloadAuthenticated.
- Inspect.

No exponer innecesariamente operaciones internas
de extracción, bloqueo, preparación, activación
o persistencia.

Evitar acoplamientos con SkeleFoo, SkelePress,
SkeleHub o cualquier agente de IA.

Cada consumidor mantiene la definición de identidad,
ubicaciones, políticas y experiencia de usuario.

## 9. Validación

Utilizar exclusivamente instalaciones sintéticas,
artefactos autenticados con claves efímeras y
directorios privados aislados.

Demostrar como mínimo:

- Instalación inicial satisfactoria.
- Actualización de una instalación administrada.
- Preservación de la versión anterior.
- Rechazo de destinos ocupados no administrados.
- Rechazo de artefactos incompatibles o alterados.
- Exclusión concurrente.
- Preservación de datos del usuario.
- Recuperación tras interrupciones relevantes.
- Repetición segura de la recuperación.
- Ausencia de modificaciones fuera de los recursos
  autorizados.

Cuando sea necesario, utiliza procesos hijos propios
y pruebas de terminación abrupta controladas.

No utilizar únicamente errores simulados cuando
la semántica real del sistema de archivos resulte
determinante.

Mantener cobertura con CGO activado y desactivado,
compatibilidad multiplataforma y CI nativa de macOS.

Preservar las comprobaciones explícitas de ejecución
de casos críticos incorporadas en UPDATE-CI-001.

## 10. Ingeniería y presupuestos

Aplicar las experiencias de FOO-ENG-001, UPDATE-002C,
UPDATE-003A y UPDATE-003B.

Priorizar:

- Contratos estabilizados antes de congelar candidatos.
- Pruebas tempranas.
- Verificación independiente previa cuando el protocolo
  lo permita.
- Presupuestos individuales y acumulados.
- Margen de correcciones.
- Evidencias asociadas al árbol correspondiente.
- Documentación proporcionada.

No realizar revisiones redundantes.

Mantener RDD activo.

Utilizar exclusivamente la integración nativa
de Gentle Shell GPUI para revisión y autoridad.

No utilizar el entorno independiente de Homebrew
para gestionar revisiones de GPUI.

Registrar tiempos, líneas, revisiones, correcciones,
tokens e intervenciones disponibles.

## 11. Autorización

Autorizo para UPDATE-003C:

- Rama o worktree aislado.
- Implementación completa dentro del alcance.
- Experimentos locales aislados.
- Pruebas sintéticas.
- Simulación controlada de interrupciones.
- Documentación y seguimiento ODD.
- Corrección de referencias obsoletas del índice ODD.
- Verificaciones independientes.
- Revisión nativa.
- Correcciones necesarias.
- Commits locales tras superar los controles aplicables.
- Registro de conclusiones en Engram.

Puedes continuar autónomamente entre las unidades
técnicas sin solicitar aprobaciones rutinarias.

Si una decisión cambia materialmente las garantías
de seguridad, confianza, propiedad o recuperación,
presenta una recomendación fundamentada antes de
implementar la parte afectada.

## 12. Restricciones

No autorizo todavía:

- Push.
- Creación de PR.
- Merge.
- Tags ni releases.
- Inicio de UPDATE-003D.
- Implementación del bootstrap mediante curl.
- Migración de instalaciones reales.
- Modificaciones de otros productos.
- Utilización de claves reales.
- Ejecución de artefactos descargados.
- Permisos elevados.
- Cambios globales de configuración.

## 13. Entrega

Presenta al finalizar:

- Arquitectura implementada.
- API pública definitiva.
- Esquema de persistencia.
- Tabla de transiciones y recuperación.
- Garantías demostradas y limitaciones.
- Resultados de pruebas y revisiones.
- Presupuestos individuales y acumulados.
- Commits y árboles aprobados.
- Tiempos efectivos.
- Evaluación de organización interna resultante.
- Estrategia recomendada de integración.
- Estimación restante para UPDATE-003D.

No necesitamos otra ronda general de planificación.

Comienza la implementación.
```

L2

```text
Apruebo la opción 1: reverificación criptográfica sin red.

Recover debe poder funcionar sin acceso a Internet,
GitHub, servicios externos ni herramientas adicionales
instaladas por el usuario.

Reutiliza el mecanismo Minisign existente y conserva
localmente la evidencia autenticada mínima necesaria.

Ten en cuenta que SHA256SUMS autentica el archivo
distribuido y no directamente los archivos extraídos.

Garantiza una vinculación verificable entre el material
firmado y los bytes efectivos que se pretenden reactivar.

No considerar suficiente un hash almacenado únicamente
en installation.json.

No aceptar claves públicas procedentes exclusivamente
del registro local que se pretende verificar.

Prioriza la solución más sencilla que preserve estas
garantías, evaluando el coste de almacenamiento de
conservar el artefacto original autenticado cuando
resulte necesario.

Limita la conservación de evidencias a las versiones
necesarias para activación, recuperación y futuro
rollback.

Si falta evidencia suficiente, rechaza la reautorización
de forma segura, preservando las versiones y los datos
existentes.

No realizar descargas automáticas durante Recover.

Mantén la separación entre recuperación de una
transacción interrumpida y rollback explícito.

Continúa con UPDATE-003C.
```

T1 slice d3ddc8f tree e7098dfa +975/-99 (512 spec lines); 17:12:47–17:31:01 UTC. Independent legacy permission regression fixed before freeze, parent verified regression and no-cgo. GPUI review-a2259abe07c843f8 approved 4 runs 84959 tokens 67.91s, no formal correction. R3-001 isolate previous-version fixture during integration.

T2 evidence slice 936bc84 tree 1fec1d23 +704/-46 through 17:46:10 UTC; 16 independent probes passed. GPUI review-cea8b54759535f1a approved 4 runs 74964 tokens 93.79s no correction. Integration tests to cover exact asset checksum selection and incompatible signed executable rejection.

T2 publication slice c6731bb tree 51c2bd73 +1009/-3 through 18:04:48 UTC. Independent APFS continuation, collisions and preservation passed after scratch metadata fix. GPUI review-f13ca0654e1cac5c approved 4 runs 84860 tokens 108.10s no correction. Integration: recheck vacancy before intent, pin continuation failures, document parent contention.

T3 b5e4493 tree 5ef26c6f +517/-26 through 18:16:53 UTC. Independent 13 tests/47 subtests passed including 8 ambiguous layouts; baseline reproduced collision. GPUI review-3479d3e39999c05f approved 4 runs 63352 tokens 65.36s no correction. Public boundary: distinguish post-confirmation evidence retirement errors and pin corrupt previous with pending absent.

T4 46917ff tree b099d30e +551/-30 through 18:28:58 UTC. Public probes passed after scratch assertion correction (16 tests, 55 subtests); Recover offline with PATH empty. GPUI review-db902243ab8fd813 approved 4 runs 71651 tokens 75.59s no correction. T5: exclude iOS from public Darwin cgo entry points (go list reproduced) and test post-confirmation cleanup failure.

T5 local checks: ten controlled SIGKILL scenarios on APFS; native 17/17 and no-cgo 2/2 required PASS markers, race and development checks passed. iOS file selection corrected. Hosted CI pending integration. Final review and commit identities tracked externally to avoid a self-referencing commit.
