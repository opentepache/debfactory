# Implementation Plan: Reconstrucción solo bajo demanda

**Branch**: `012-rebuild-on-demand` | **Date**: 2026-12-09 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/012-rebuild-on-demand/spec.md`

## Summary

La comprobación completa de lo publicado deja de ser automática. Hoy la disparan un cambio de
herramienta que toca `build-paths.txt`, un cambio de `config/` o una diferencia no calculable;
con esta fase solo la dispara la etiqueta `rebuild-all` (o, por falla segura, no poder leer las
etiquetas) (D1, D2). Lo demás pasa a ser información:

1. **Decisión**: en `Decide` (`internal/ci/rebuild.go`), `All = Label || LabelsUnreadable`. Las
   rutas de construcción cambiadas, los archivos de configuración cambiados y la diferencia no
   calculable se conservan como datos para los avisos (D1, D3).
2. **Política de contenido**: una comparación nueva de la configuración de la base con la del
   checkout detecta cambios en licencias, lintian, dependencias ELF, mantenedor, imagen de
   autocompletados y nivel 2, y el informe recomienda la etiqueta (D4, FR-010a).
3. **Informe**: una línea `reconstrucción:` con la decisión y líneas `aviso:` con lo que cambió sin
   comprobarse, iguales en el PR, en `ci matrix` y en `main` (D7).
4. **Sin cambios** en el flujo de `main` (paso 3b), en la validación de manifiestos cuando cambia
   `ci.code_paths`, en las ampliaciones ni en la verificación de la PC antes de firmar (D5, D6).

Un solo PR en debfactory y, después, el PR de `debfactory.version` en `packages` (D9).

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`).

**Primary Dependencies**: las de hoy. `go.yaml.in/yaml/v3` para leer la configuración como YAML
genérico (D4) y `git` (`diff --name-only`, `show`) como ya usa `internal/ci`. Sin dependencias
nuevas.

**Storage**: ninguno nuevo. La decisión vive en el plan JSON y en los informes; `<data>/tool.git`
(clon parcial de la herramienta, fase 010) se sigue usando para los avisos.

**Testing**: `go test ./internal/ci/`.
- Tabla de `Decide` y de `Lines` con los casos del contrato.
- `PlanPR` con repositorios git de fixture: cambio de herramienta, de configuración, de política,
  con y sin etiqueta, con etiquetas ilegibles.
- Paso 3b de `ci main` (`rebuild_main_test.go`) con el cliente falso de GitHub: sin etiqueta no
  compara; con etiqueta, sí.
- Detección de política con YAML equivalente distinto en formato (sin aviso) y con claves
  cambiadas (aviso).

**Target Platform**: los runners del PR (GitHub y el propio) y la PC de publicación.

**Project Type**: CLI (`debfactory ci`).

**Performance Goals**: un PR de solo herramienta o solo configuración en < 5 min (SC-001), y su
publicación en `main` en < 5 min (SC-002).

**Constraints**: un fallo al calcular la diferencia o la política solo avisa; nunca bloquea ni
reconstruye. La falla segura se limita a las etiquetas.

**Scale/Scope**: unos 30 paquetes publicados. Unas 150 líneas de Go cambiadas en `internal/ci`
(decisión, política, líneas), más pruebas y documentación.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | Sin cambios en manifiestos ni en el esquema de configuración | ✅ |
| II. Dos niveles | El nivel 2 sigue con doble compilación en cada publicación (FR-012) | ✅ |
| III. Cadena de suministro | Sin cambios: cada paquete que se publica pasa descarga verificada, atestaciones y verificación de la PC | ✅ |
| IV. Licencias | El gate corre en cada construcción, como hoy. Un cambio de `licenses.yaml` avisa y recomienda la etiqueta (FR-010a); lo publicado ya pasó el gate con la política vigente al publicarse | ✅ |
| V. No duplicar | No aplica | ✅ |
| VI. Versionado | No aplica | ✅ |
| VII. Reproducible y verificable | Cada publicación sigue exigiendo la reconstrucción local del nivel 1 con el mismo sha256, la doble compilación del nivel 2, lintian y la instalación en cada suite y arquitectura (FR-012). La comprobación preventiva de todo lo publicado tras un cambio de herramienta era de la fase 010, no de la constitución. Riesgo aceptado y mitigación en research D8 | ✅ |
| VIII. Automatización | El camino feliz (versión nueva → publicar) no cambia ni pide intervención. La etiqueta es una decisión opcional del mantenedor, informada por los avisos | ✅ |
| IX. Simplicidad operativa | Menos trabajo en cada PR; ninguna opción ni servicio nuevo | ✅ |
| X. La IA propone | No aplica | ✅ |

**Flujo y quality gates**: los siete gates siguen aplicando a todo paquete que se publica, en el
mismo orden. Lo que deja de correr sin la etiqueta es la repetición de los gates 4–6 sobre
versiones ya publicadas que no cambian.

**Post-diseño**: sin violaciones; Complexity Tracking vacío. No hace falta enmendar la
constitución. La fase sustituye partes de la fase 010 (FR-008, la última frase de FR-009, FR-010,
SC-004, y de su historia 2 el párrafo inicial y los escenarios 2 y 4), lo que se anota en su spec
al implementar.

## Project Structure

### Documentation (this feature)

```text
specs/012-rebuild-on-demand/
├── plan.md              # este archivo
├── research.md          # D1–D9
├── data-model.md        # RebuildDecision y política de contenido
├── quickstart.md        # validación local y en packages
├── contracts/
│   └── pipeline.md      # líneas del informe, plan JSON y tabla de comportamiento
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code

```text
internal/ci/
├── rebuild.go               # Decide (All solo con etiqueta), motivos, Lines (reconstrucción:/aviso:)
├── policy.go                # nuevo: ContentPolicy(base, head) → claves de política cambiadas (D4)
├── plan.go                  # PlanPR/decideTool: LabelsUnreadable, Policy; Compare solo con All
├── pr.go                    # línea de validación sin "se compara lo publicado"
├── run.go                   # paso 3b: rebuildDecision con Policy y LabelsUnreadable; mergedLabel
├── rebuild_test.go          # tablas de Decide y Lines
├── policy_test.go           # nuevo
├── plan_rebuild_test.go     # PlanPR con fixtures git
└── rebuild_main_test.go     # paso 3b

docs/operacion-ci.md         # §3 y "Reconstrucción selectiva y rebuild-all" reescritas (FR-014)
specs/010-incremental-fast-pipeline/spec.md   # nota de sustitución en FR-008–FR-010
```

En `packages` (PR aparte, tras integrar): `debfactory.version` y el comentario de `ci.code_paths`
en `config/debfactory.yaml`.

**Structure Decision**: todo el cambio queda en `internal/ci`, donde ya vive la decisión de la
fase 010; la detección de política va en un archivo aparte porque es la única lógica nueva.

## Complexity Tracking

Sin violaciones que justificar.
