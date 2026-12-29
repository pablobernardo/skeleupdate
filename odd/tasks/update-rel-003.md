# UPDATE-REL-003 — SkeleUpdate v0.4.0
Documentation and release preparation only. Publication requires separate approval.

## Specs

S1. “Preserva el commit original mediante merge commit.” Verify UPDATE-004 tree and main CI. Keep R3-001 as a follow-up.
S2. “Actualiza el ejemplo de instalación a v0.4.0.” Reconcile README.md, CHANGELOG.md and directly affected references. Avoid time-sensitive claims; preserve historical introduction versions.
S3. “Documenta InspectForUpdate y su finalidad sin duplicar documentación existente.” Separate administrative compatibility from authenticity, platform availability, authorization and success. No code or dependency changes.
S4. “Valida desde un consumidor Go temporal independiente el commit integrado, sin replace locales y sin depender del checkout de desarrollo.” Compare legacy and modern installations. Reuse apidiff only for identical code. English release notes; no tag or release.

## Tasks

T1 [candidate] S1–S4 — documentation worker; commit `docs: prepare SkeleUpdate v0.4.0 (UPDATE-REL-003)`. Parent verifies the final remote SHA in the delivery report.

## Log

L1
```text
Apruebo UPDATE-004 y autorizo su integración
remota y la preparación de SkeleUpdate v0.4.0.

## Fase A — Integración

Rama: feat/update-004

Commit aprobado:
359e53757c14fbe20a44f1161311fb4053f3c4b8

Árbol aprobado:
de75b325ecf8d2b22e69c444aa7275cb9b132e39

Autorizo push, creación de una única PR,
seguimiento de CI y merge.

Preserva el commit original mediante merge commit.

Verifica la equivalencia exacta del árbol aprobado
e integrado y la CI posterior de main.

Mantén RDD activo y utiliza exclusivamente la
integración nativa de GPUI.

Reutiliza las aprobaciones existentes cuando el
protocolo lo permita.

No modifiques el candidato por la observación
informativa R3-001. Consérvala como seguimiento.

## Fase B — UPDATE-REL-003

Prepara el candidato de publicación v0.4.0.

Realiza una conciliación documental mínima:

- README.md.
- CHANGELOG.md.
- Referencias directamente afectadas.
- Registro ODD correspondiente.

He observado que el README todavía contiene
"Once v0.3.0 is published" y el comando go get
apunta a v0.3.0.

Evita expresiones temporales que queden obsoletas
al publicar la release.

Actualiza el ejemplo de instalación a v0.4.0.

Conserva las referencias históricas que identifiquen
correctamente cuándo se introdujo cada capacidad.

Documenta InspectForUpdate y su finalidad sin
duplicar documentación existente.

Mantén explícita la diferencia entre compatibilidad
administrativa, autenticidad, disponibilidad de
plataforma y autorización de actualización.

No introduzcas funcionalidades adicionales.

## Fase C — Validación

Autorizo los commits documentales necesarios,
push, PR, CI y merge correspondientes a la
preparación de la release.

Reutiliza las evidencias existentes de apidiff
si el código público permanece idéntico.

Valida desde un consumidor Go temporal independiente
el commit integrado, sin replace locales y sin
depender del checkout de desarrollo.

Comprueba especialmente la distinción entre
instalaciones administrativas heredadas y modernas
mediante la API pública.

Prepara las notas de publicación en inglés.

Título propuesto:

SkeleUpdate v0.4.0 — Administrative compatibility inspection

Registra tiempos, presupuesto efectivo, tokens
y resultados de las revisiones.

No modifiques SkeleFoo ni otros productos.
No reabras la evaluación arquitectónica.
No introduzcas nuevas dependencias.

NO crees todavía la etiqueta v0.4.0.
NO publiques todavía la GitHub Release.

Al finalizar presenta el candidato definitivo,
las notas de publicación y tu recomendación GO/NO-GO.

Deja exclusivamente pendiente mi autorización
expresa para publicar.
```

L2 UPDATE-004 integrated via [#20](https://github.com/pablobernardo/skeleupdate/pull/20) as 81e5fb4, preserving 359e537 and tree de75b32. [Main CI](https://github.com/pablobernardo/skeleupdate/actions/runs/52508140687) passed. R3-001 (direct sentinel equality coverage) remains a separate follow-up.
L3 Reuse [UPDATE-004](update-004.md) API evidence for the unchanged Go sources: InspectForUpdate is the only addition since v0.3.0. No publication is part of this candidate.
