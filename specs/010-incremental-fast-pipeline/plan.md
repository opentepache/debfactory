# Implementation Plan: Pipeline incremental y más rápido

**Branch**: `010-incremental-fast-pipeline` | **Date**: 2026-11-29 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/010-incremental-fast-pipeline/spec.md`

## Summary

Cinco correcciones al pipeline hospedado de la fase 009:

1. **Ampliaciones hospedadas**: las ampliaciones (suite o arquitectura nueva de una versión
   publicada) entran a la matriz de GitHub solo con sus combinaciones nuevas; la PC acepta solo esos
   artefactos y repone lo publicado desde su almacén, verificado contra el estado firmado (D1, D2).
2. **Reconstrucción selectiva**: un cambio de `debfactory.version` solo reconstruye lo publicado si
   el diff de la herramienta toca su `build-paths.txt`; la etiqueta `rebuild-all` lo fuerza; si el
   diff no se puede calcular, se reconstruye todo (D3–D6).
3. **Lintian del nivel 2 completo**: `.deb` en el job `level2 build` de GitHub y `.dsc` en `accept`
   de la PC, además de lo que ya existe (D7).
4. **Pruebas de la herramienta**: `just check` sin compilar `testdata`; arm64 en una sola suite en
   los E2E; paquete sintético `tepache-tiny` servido en local y bob como canario (D8).
5. **Notificaciones**: marca de fallo informado para el paso de respaldo y cierre de todas las etapas
   globales al volver a pasar (D9).

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`)

**Primary Dependencies**: las de la fase 009 (sin dependencias nuevas): git, Docker/Podman para
contenedores de suite, lintian en contenedor, aptly, GitHub Actions y su API REST/GraphQL.

**Storage**: archivos — `repo/state.yaml`, `repo/audit.jsonl`, almacén local del repositorio,
`dist/`; nuevo `build-paths.txt` en la herramienta y clon parcial `<data>/tool.git` en la PC.

**Testing**: `go test` (unit, `-tags integration`, `-tags e2e`), fake de GitHub (`internal/ci/citest`),
`testutil.Redirect` para servir releases en local.

**Target Platform**: PC Debian amd64 (runner `pub`) y runners estándar de GitHub `ubuntu-24.04` /
`ubuntu-24.04-arm`.

**Project Type**: CLI (`debfactory`) + workflows del repositorio de paquetes.

**Performance Goals**: ampliación de ghostty a una suite < 45 min de reloj y job `publish` < 20 min
(SC-001); PR de herramienta sin cambios de construcción < 10 min (SC-003); `just tool-install`
≤ 15 min (SC-006).

**Constraints**: jobs hospedados sin secretos; nada se publica sin verificación de la PC; ningún
sha256 publicado cambia (SC-008); el flujo local completo sigue disponible como respaldo.

**Scale/Scope**: 9 paquetes (1 de nivel 2), 7 suites, 2 arquitecturas.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | Sin cambios en manifiestos; `rebuild-all` es una etiqueta y `build-paths.txt` un dato | ✅ |
| II. Dos niveles | Mismos niveles; el nivel 1 sigue sirviendo un `.deb` a todas las suites | ✅ |
| III. Cadena de suministro | `--published` verifica el sha256 del estado antes de probar; `.orig` de una ampliación contra lockfile y estado; nada se descarga de orígenes nuevos salvo el repositorio APT propio y el repositorio público de la herramienta (solo lectura, solo para el diff) | ✅ |
| IV. Licencias | Sin cambios; las etiquetas de licencia siguen sin override (FR-015) | ✅ |
| V. No duplicar | No aplica | ✅ |
| VI. Versionado | Sin cambios; las ampliaciones no cambian versiones | ✅ |
| VII. Reproducible y verificable | Lintian en todos los `.deb` y `.dsc` de nivel 2; prueba de instalación en cada combinación nueva; las publicadas ya pasaron la suya y su sha256 está firmado; si falla una combinación nueva no se publica ninguna (FR-003a). Transparencia: la procedencia de una versión ampliada conserva la original y agrega lo nuevo con su run, y `verify` comprueba cada `.deb` contra su run (FR-005a, data-model §8). Saltar la comparación sin cambios de construcción no publica nada nuevo; con duda, se compara todo | ✅ |
| VIII. Automatización | Las ampliaciones siguen sin intervención; los issues duplicados desaparecen y los resueltos se cierran solos; la marca de fallo informado guarda la etapa, así que un fallo posterior sin informe sigue notificándose (FR-020) | ✅ |
| IX. Simplicidad operativa / verificación en la PC | La PC sigue verificando atestaciones, doble compilación y lintian de los `.deb` nuevos, y hace **siempre** la prueba de humo amd64: con el `.deb` amd64 nuevo o, en una ampliación sin amd64 nuevo, con el `.deb` amd64 publicado de esa versión, verificado contra el estado (FR-003); la decisión de reconstrucción la toma la PC por su cuenta (D6), con la lista de rutas de la versión nueva; el respaldo local se mantiene | ✅ |
| X. La IA propone | No aplica | ✅ |

**Nota IX (reconstrucción local del nivel 1)**: en una ampliación de nivel 1 la PC reconstruye el
`.deb` (minutos, sin compilar) y exige el sha256 publicado, igual que en una versión nueva; así se
cumple la constitución IX sin enmienda y sin recompilar nada de nivel 2.

**Nota IX (prueba de humo amd64)**: la constitución exige la prueba de humo amd64 en la PC antes de
firmar, sin excepción por ampliación; por eso una ampliación solo a arm64 hace la prueba de humo con
el `.deb` amd64 ya publicado de la versión (del almacén, sha256 verificado) en vez de omitirla.

**Post-diseño** (revisado tras `/speckit-analyze`): sin violaciones; no se necesita enmienda (la
1.12.0 cubre la fase).

## Project Structure

### Documentation (this feature)

```text
specs/010-incremental-fast-pipeline/
├── plan.md              # este archivo
├── research.md          # D1–D9
├── data-model.md        # ampliación, decisión de reconstrucción, build-paths.txt, matriz
├── quickstart.md        # validación de punta a punta
├── contracts/
│   └── pipeline.md      # órdenes, configuración y workflows
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
build-paths.txt                     # nuevo: conjunto de construcción (embebido)
internal/version/buildpaths.go      # nuevo: go:embed de build-paths.txt
internal/ci/
├── plan.go                         # Plan.Rebuild; PlanPR con decisión selectiva y etiqueta
├── rebuild.go                      # nuevo: diff de la herramienta contra build-paths.txt de `to` (PR y PC)
├── matrix.go                       # ampliaciones: combinaciones nuevas, Published en nivel 1
├── accept.go                       # accept de ampliaciones; reposición desde el almacén; humo amd64; lintian del .dsc
├── provenance.go                   # fusión de provenance.json en ampliaciones; run por atestación
├── run.go                          # checkCode con la decisión; StagePassed de etapas de publicación
├── pr.go                           # líneas `reconstrucción:` del informe de la PR
├── notify.go                       # marca debfactory-reported con etapas; ci notify la respeta
├── doctor.go                       # etiqueta rebuild_all
└── workflowlint.go                 # pr.yml con labeled
internal/forge/github.go            # PR de un commit (GET commits/{sha}/pulls)
internal/verify/verify.go           # cada .deb contra el run de su atestación
internal/site/render.go             # página de procedencia con run por atestación y prueba
internal/build/hosted.go            # level2 source --suites; level2 build con lintian (+ hosted_test.go)
internal/installtest/               # test --published (baja y verifica el .deb publicado)
internal/config/config.go           # ci.labels.rebuild_all
internal/repotest/                  # E2E: arm64 en una suite, tepache-tiny (tiny.go), canario bob
cmd/debfactory/                     # banderas nuevas
ci/workflows/{pr,main}.yml          # plantillas de los workflows de packages
testdata/project/packages/tepache-tiny/   # manifiesto del paquete sintético
testdata/fixtures/tiny/             # fuente Go del binario sintético
justfile                            # check sin build/test de testdata; e2e sin build previo
docs/operacion-ci.md                # ampliaciones, rebuild-all, notificaciones
```

**Structure Decision**: proyecto Go único existente; los cambios se concentran en `internal/ci`,
`internal/build/hosted.go`, `internal/installtest` y `internal/repotest`. Los workflows de
`packages` se actualizan desde las plantillas de `ci/workflows/` y los empuja el mantenedor.

## Orden sugerido

1. US1 (ampliaciones) — urgente antes de la próxima suite.
2. US2 (reconstrucción selectiva).
3. US5 (notificaciones) — pequeño e independiente.
4. US3 (lintian) — primero `debfactory lint` sobre ghostty publicado, luego el gate.
5. US4 (pruebas) — al final, para medir el tiempo con todo lo anterior.

## Complexity Tracking

Sin violaciones de la constitución.
