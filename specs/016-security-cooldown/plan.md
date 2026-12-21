# Implementation Plan: Versiones de seguridad con espera corta

**Branch**: `016-security-cooldown` | **Date**: 2026-12-16 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/016-security-cooldown/spec.md`

## Summary

El detector de versiones (specs/005) deja de esperar 48 h una versión que corrige un aviso de
seguridad publicado: le basta con `watch.security_cooldown` (6 h). Además, ya no espera al ciclo
completo de 24 h para proponer una versión que cumplió su espera: el lanzamiento horario revisa
solo los paquetes cuya espera venció.

1. **`internal/watch`** (lógica pura): `Advisory`, normalización de versiones corregidas,
   `Fixes` con la regla de serie (D2) y `Pick` con espera por versión y `next` (D3).
2. **`internal/forge`**: consultas de avisos del repositorio upstream y de la base global (con
   ETag), y poner o quitar etiquetas de un PR (D1, D8).
3. **`internal/ci/watch.go`**: segunda pasada de `Pick` con avisos solo si hay versiones en espera,
   `due` y revisión parcial en el estado (D5), PR y resumen marcados (D8).
4. **`internal/config`** y **`internal/manifest`**: `watch.security_cooldown`,
   `ci.labels.security` y `watch.advisory_db` opcional (D6, D7); `ci doctor` crea la etiqueta.
5. **packages**: `security_cooldown: 6h` en la configuración y `debfactory.version`.

Nada de esto toca la construcción, las pruebas, la firma ni la publicación: solo cuándo y cómo
se abre el PR.

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`).

**Primary Dependencies**: las de hoy (`net/http`, `encoding/json`, el validador de JSON Schema de
`internal/manifest`). Nada nuevo.

**Storage**: `config/debfactory.yaml` y manifiestos de `packages`; `state.json` del detector en la
caché de Actions (dos claves nuevas: `advisories`, `due`).

**Testing**: tablas en `internal/watch`; `httptest` en `internal/forge`; el servidor falso de
GitHub de `internal/ci/watch_test.go` con los endpoints de avisos y etiquetas; datos reales de
hugo de diciembre de 2026 como fixture. Sin servicios reales.

**Target Platform**: job `watch` de `packages` en un runner de GitHub (como hoy).

**Project Type**: CLI (`debfactory ci watch`).

**Performance Goals**: un lanzamiento horario sin `due` vencido no hace ninguna petición; un ciclo
completo solo añade una o dos consultas por paquete con versiones en espera (304 si no cambió).

**Constraints**: un error nunca acorta la espera (FR-008); el auto-merge no cambia (FR-011);
respeta `watch.rate_reserve`; ningún permiso nuevo de la App.

**Scale/Scope**: 43 paquetes; en la práctica 0–5 en espera por ciclo.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | La espera de seguridad es configuración global; el identificador en la base global es un campo opcional y genérico del manifiesto; ninguna lógica por paquete | ✅ |
| II. Dos niveles | Sin cambios (el detector sigue sin manejar el nivel 2, como en specs/005) | ✅ |
| III. Cadena de suministro | Acortar la espera no salta ninguna verificación: el PR pasa por el lockfile, checksums, firmas fijadas, procedencia y la doble verificación de la PC como cualquier otro (FR-012). Solo cuentan avisos que publica quien administra el repositorio upstream o que GitHub revisó (aclaración 3); un error nunca acorta la espera; y la vía rápida se limita a la serie de la versión corregida (aclaración 5) | ✅ |
| IV. Licencias | Sin cambios: el gate de licencia del detector y del pipeline aplica igual | ✅ |
| V. No duplicar | Sin cambios | ✅ |
| VI. Versionado | Sin cambios: la comparación sigue siendo la de dpkg (`watch.Compare`) | ✅ |
| VII. Reproducible y verificable | Sin cambios en lo publicado; el PR enlaza los avisos que justifican la espera corta | ✅ |
| VIII. Automatización | Menos espera manual en el camino feliz; los fallos de la consulta se informan en el resumen y, los de etiqueta o PR, en el issue del ciclo (paquete, etapa, motivo) | ✅ |
| IX. Simplicidad operativa | Sin servicios nuevos: dos endpoints más de la API que ya usa el detector y el mismo disparador horario. Se explica en un párrafo (§ Summary) y se opera con lo de siempre (`config/debfactory.yaml`, `ci doctor --fix`) | ✅ |
| X. La IA propone | El texto de upstream (resumen del aviso) solo se muestra escapado en el PR; no decide nada. Lo que decide son campos estructurados (versiones corregidas, retirado, tipo) | ✅ |

**Flujo y quality gates**: sin cambios. El PR de seguridad pasa `verify` como cualquier otro y lo
integra el mantenedor.

**Post-diseño**: sin violaciones; Complexity Tracking vacío. El único riesgo nuevo es un aviso
publicado por una cuenta upstream comprometida para adelantar un release malicioso: el margen baja
de 48 h a 6 h, pero el release sigue pasando todas las verificaciones y la integración manual
(auto-merge desactivado en todos los paquetes).

## Project Structure

### Documentation (this feature)

```text
specs/016-security-cooldown/
├── plan.md              # este archivo
├── research.md          # D1–D9: endpoints, regla de serie, flujo, caché, revisión parcial, config, manifiesto, PR, pruebas
├── data-model.md        # config, manifiesto, aviso, candidata, estado y resumen
├── quickstart.md        # validación en debfactory, contra GitHub y en packages
├── contracts/
│   ├── pr-seguridad.md          # título, etiqueta y cuerpo del PR de seguridad
│   └── config-y-manifiesto.md   # security_cooldown, labels.security, advisory_db y ciclos
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
internal/watch/
├── advisory.go          # nuevo: Advisory, PatchedVersions, Fixes, serie
├── advisory_test.go
├── candidate.go         # Pick con espera por versión, next, Candidate.Advisories, Waiting.Security
└── candidate_test.go
internal/forge/
├── watch.go             # RepoAdvisories, GlobalAdvisories (ETag), AddLabels, RemoveLabel
└── watch_test.go
internal/ci/
├── watch.go             # estado (advisories, due), revisión parcial, segunda pasada, PR y resumen
├── watch_test.go
└── doctor.go            # etiqueta ci.labels.security
internal/config/config.go          # watch.security_cooldown, ci.labels.security
internal/manifest/types.go         # Watch.AdvisoryDB
schema/manifest.v1.schema.json     # watch.advisory_db
docs/operacion-ci.md               # §6 detector: espera de seguridad y revisión parcial
```

En `packages`: `config/debfactory.yaml` (`watch.security_cooldown: 6h`) y `debfactory.version`.

**Structure Decision**: un solo repositorio de código (debfactory) siguiendo la división de
specs/005: lógica pura en `internal/watch`, E/S de GitHub en `internal/forge`, orquestación en
`internal/ci`.

## Complexity Tracking

Sin violaciones.
