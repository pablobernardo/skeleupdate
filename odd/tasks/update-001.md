# UPDATE-001 — GitHub release discovery
SkeleUpdate only: initial commit and non-force origin push authorized after resolution. Started 2026-12-27 21:40 UTC.

## Specs
S1 “go.mod: go 1.27.5” “GOTOOLCHAIN=local durante desarrollo y CI.” “Documentación mínima, AGENTS.md, licencia MIT y ODD.” “CI básica.”
S2 “Utiliza un estado tipado en el resultado, en lugar del booleano Available.” “Mantén reservada la representación cero para evitar interpretar un resultado sin inicializar como válido.” “Mantén Check(ctx, Config) y AssetName func(tag string) string como propones.”
S3 “Si existen varias releases distintas con la máxima precedencia y es necesario seleccionar una actualización, devuelve un error explícito de ambigüedad.” “No dependas del orden de respuesta de GitHub para resolver empates.” “Incorporación de golang.org/x/mod/semver.”
S4 “Consulta de GitHub Releases.” “Selección de la release estable correspondiente.” “Selección inequívoca del artefacto compatible.” “Gestión de errores, cancelación mediante context.Context, límites de recursos y tiempos de espera.” “Pruebas deterministas sin dependencia obligatoria de servicios externos.”
S5 “Autorizo también expresamente la integración experimental en SkeleFoo mediante un worktree hermano aislado.” “Utiliza un go.work temporal externo a ambos repositorios, seleccionado mediante GOWORK.” “No introduzcas dependencias locales permanentes.”
S6 “Versión inferior a la publicada.” “Versión igual a la publicada.” “Versión superior a la publicada.” “Versión dev no comparable.” “Salida humana y JSON conforme al contrato aplicable.” “Comprueba que el binario utiliza efectivamente la biblioteca local SkeleUpdate.” “Verifica también SkeleUpdate independientemente del workspace temporal mediante GOWORK=off.”
S7 “Mantén RDD activo.” “No amplíes el alcance hacia UPDATE-002 o UPDATE-003.” “No alteres posteriormente el árbol revisado para incorporar documentación de cierre sin evaluar las consecuencias para la revisión.”

S8 “Correcciones necesarias dentro del alcance aprobado.” “Commit local con identidad Git habitual.” “Push al remoto origin configurado, sin force push.”

## Tasks
T1 S1–S4 Library + deterministic checks | parallel selection/transport, parent foundation | uncommitted
T2 S5–S6 Experimental CLI + live validation | isolated SkeleFoo v0.2.0 | uncommitted
T3 S7 Independent verification and native review | parent | no commits

T4 S4, S8 Secondary rate-limit classification and initial delivery | parent | pending review

## Log
L1 “Apruebo la propuesta técnica de UPDATE-001 y autorizo el inicio de la implementación.”
L2 “Apruebo utilizar directamente Go 1.27.5.”
L3 Approved contract: highest stable full SemVer (optional v); exact asset only for upgrades, no fallback. GitHub only, 10s total, 5 pages of 100, 2 MiB/page. Discovery does not authenticate artifacts.
L4 Post-freeze evidence belongs in Engram, not in the reviewed tree.
L5 T1 passed 21:45:48 UTC: Go 1.27.5, local toolchain, workspace and proxy off, tidy -diff, verify, gofmt, vet, tests and race. T2 uses isolated v0.2.0 (635f226).
L6 T2: v0.2.0 worktree, temporary external GOWORK, 21:48:02 UTC vet/test/race passed offline. go list and nm verified local library; 14 differential invocations matched. Live human/JSON: v0.1.0 -> v0.2.0 skelefoo_v0.2.0_darwin_arm64.tar.gz, v0.2.0 current, v9.0.0 ahead, dev invalid exit 1. SkeleUpdate tree 1bad2653935b69960d99e6c9e37af430e6af145d +896, 38366 diff bytes. T3 underway.
L7 T3: short page with GitHub next relation reproduced (1 instead of 2) and fixed before review. Offline tests, race and vet passed. Independent library execution blocked: isolation requires a HEAD commit. No commits authorized.
L8 The initial 500-release boundary finding was corrected. Oversized pages are rejected during decoding. The escalated review was released without approval through an authorized terminal disposition.
L9 “Quiero resolver el bloqueo del candidato aa76cf0c y continuar hasta su publicación en GitHub.” No tags, releases or consumer delivery. SkeleFoo remains an isolated experiment.
L10 A documented secondary-limit 403 without Retry-After or exhausted primary quota reproduced as generic forbidden. Added bounded diagnostic recognition and a regression test. Focused and full offline tests, race, vet, module verification and formatting passed.
