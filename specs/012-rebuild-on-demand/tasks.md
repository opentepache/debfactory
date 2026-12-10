# Tasks: Reconstrucción solo bajo demanda

**Input**: documentos de `specs/012-rebuild-on-demand/` (plan, research D1–D9, data-model,
contracts/pipeline.md, quickstart)

**Tests**: sí. El proyecto exige pruebas sin servicios reales (`httptest`, fixtures git de
`internal/ci`), y las pruebas existentes de la fase 010 cambian de expectativa.

**Organization**: por historia de la spec. US1 y US2 comparten la decisión (fase 2); US3 es la
etiqueta.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Leer `internal/ci/rebuild.go`, `internal/ci/plan.go` (`PlanPR`, `decideTool`,
  `PRInput`), `internal/ci/run.go` (paso 3b, `rebuildDecision`, `mergedLabel`, `checkCode`),
  `internal/ci/pr.go`, `internal/ci/matrix.go` y las pruebas `internal/ci/rebuild_test.go`,
  `internal/ci/plan_rebuild_test.go` y `internal/ci/rebuild_main_test.go`, para ubicar cada uso de
  `RebuildDecision` y de los motivos `build-paths`, `config` y `diff-unavailable`

---

## Phase 2: Foundational (la decisión nueva)

**Purpose**: `RebuildDecision` y `Decide` con la regla de la fase 012; bloquea todas las
historias.

- [X] T002 Reescribir la tabla de `TestDecide` en `internal/ci/rebuild_test.go` con la regla de
  data-model §1: "`All` MUST ser `Label || LabelsUnreadable`. Ningún otro campo lo pone en
  verdadero"; `Reason` ∈ {`label-unreadable`, `label`, `none`} con esa precedencia; casos: solo
  rutas de construcción, solo config, diferencia no calculable (`Detail` lleno, `All` falso),
  etiqueta, etiquetas ilegibles, y combinaciones, incluida herramienta comparada bien + etiquetas
  ilegibles (`Detail` vacío, `LabelDetail` lleno) (deben fallar antes de T003)
- [X] T003 En `internal/ci/rebuild.go`: agregar `Policy []string` (`json:"policy,omitempty"`) y
  `LabelsUnreadable bool` (`json:"labels_unreadable,omitempty"`) y `LabelDetail string`
  (`json:"label_detail,omitempty"`) a `RebuildDecision`; `Detail` queda solo para la herramienta
  ("`LabelDetail` MUST estar lleno si y solo si `LabelsUnreadable`", data-model §1); sustituir las
  constantes de motivo por `ReasonLabelsUnreadable = "label-unreadable"`, `ReasonLabel`,
  `ReasonNone`; cambiar la firma de `Decide` para recibir `label, labelsUnreadable bool` y
  `policy []string`; un error de `buildPathsDiff` solo llena `Detail`; `All = Label ||
  LabelsUnreadable`; actualizar el comentario de `Decide` y del tipo (specs/012, D1–D3)
- [X] T004 En `internal/ci/plan.go` (`decideTool`) e `internal/ci/run.go` (`rebuildDecision`):
  quitar los retornos con `All: true` cuando no se puede leer `debfactory.version` o crear el clon
  `<data>/tool.git`; en su lugar llenar `Detail` y seguir (aviso, no decisión). Pasar
  `in.LabelsUnreadable` y `in.Labels` por separado a `Decide` en lugar de combinarlos en `label`
- [X] T005 Hacer que `mergedLabel` en `internal/ci/run.go` devuelva `(label, unreadable bool,
  detail string)`: un error al listar commits o leer PR da `unreadable=true` con el error en
  `detail`, en lugar de contar como etiqueta; ajustar su llamada en `rebuildDecision` para pasar
  ese `detail` a `LabelDetail` (nunca a `Detail`); en `PlanPR`, el error de `PR_LABELS` va también a
  `LabelDetail`

**Checkpoint**: `go test ./internal/ci/ -run TestDecide` pasa.

---

## Phase 3: User Story 1 - Un PR solo construye los paquetes que cambia (P1) 🎯 MVP

**Goal**: en un PR que cambia un paquete y además `config/` o `debfactory.version`, solo ese
paquete entra en el plan.

**Independent Test**: `PlanPR` con un fixture que cambia un manifiesto y `config/debfactory.yaml`
da `Test` con ese paquete y `Compare` vacío.

- [X] T006 [US1] Actualizar `TestPlanPRRebuild` en `internal/ci/plan_rebuild_test.go`: los casos
  "cambia config" y "cambia herramienta con rutas de construcción" esperan `Compare` vacío y
  `Rebuild.All == false`; agregar el caso "paquete cambiado + config" (solo ese paquete en
  `Test`, `Compare` vacío; si la misma versión ya está publicada, sigue en `Compare` como hoy)
- [X] T007 [US1] Confirmar en `internal/ci/plan.go` (`PlanPR`) que el bloque que agrega todo lo
  publicado a `Compare` depende solo de `p.Rebuild.All` (sin cambios si T003–T004 están bien) y
  actualizar sus comentarios (specs/012, FR-001)
- [X] T008 [US1] Cambiar la línea de `internal/ci/pr.go` a `cambian <archivos>: se validan todos
  los manifiestos` (sin "y se compara lo publicado"), según contracts/pipeline.md, y ajustar la
  prueba de `ci pr` que la busca (`grep -rn "se compara lo publicado" internal/`)

**Checkpoint**: US1 funcional; un PR de paquete + config construye solo el paquete.

---

## Phase 4: User Story 2 - Herramienta o configuración no reconstruyen nada (P1)

**Goal**: PR y `main` sin comparar nada por cambios de herramienta o configuración, con avisos
completos, incluida la recomendación por política de contenido (FR-008–FR-011, FR-010a).

**Independent Test**: un PR de fixture que solo sube `debfactory.version` (con rutas de
construcción cambiadas) o solo cambia `lintian` da `Compare` vacío, las líneas `aviso:` del
contrato, y en `ci main` no hay `compare:`.

### Tests

- [X] T009 [P] [US2] Crear `internal/ci/policy_test.go`: base y head como contenidos YAML;
  casos: solo comentarios o reordenado (sin política), `site.app` cambiado (sin política),
  `lintian.never_override_patterns` cambiado → `[lintian]`, `licenses.yaml` cambiado →
  `[licenses]`, varias claves → orden `licenses, lintian, elf_dependencies, maintainer,
  completions_image, level2`, YAML de la base inválido o ausente → la clave cuenta como cambiada
- [X] T010 [P] [US2] Reescribir `TestRebuildLines` en `internal/ci/rebuild_test.go` con todas las
  líneas de contracts/pipeline.md: una sola línea `reconstrucción:` (etiqueta, etiquetas
  ilegibles con detalle, "solo los paquetes cambiados; lo publicado no se compara" solo si hay
  avisos), las `aviso:` en orden herramienta → configuración → política, y la variante sin
  coletilla de acción cuando `All`

### Implementation

- [X] T011 [US2] Crear `internal/ci/policy.go` con `ContentPolicy(ctx, root, base string,
  changed []string) []string`: si `config/licenses.yaml` está en `changed`, compara
  `git show <base>:config/licenses.yaml` con el del checkout como YAML genérico (`go.yaml.in/yaml/v3`
  a `map[string]any`, `reflect.DeepEqual`); si `config/debfactory.yaml` está en `changed`, compara
  las claves `lintian`, `elf_dependencies`, `maintainer`, `completions_image`, `level2`;
  "Archivo ausente en un lado, ilegible o con YAML inválido en la base: la clave (o `licenses`)
  cuenta como cambiada" (data-model §2); usar `config.LicensesFile` y la constante del archivo
  principal de `internal/config`; comentario `// … (specs/012, research D4)`
- [X] T012 [US2] Reescribir `(*RebuildDecision).Lines` en `internal/ci/rebuild.go` según
  contracts/pipeline.md (prefijos `reconstrucción:` y `aviso:`, orden, coletillas, `+N` de rutas,
  `short()` de las versiones) y actualizar su comentario
- [X] T013 [US2] Llamar a `ContentPolicy` en `PlanPR` (`internal/ci/plan.go`, base = `base`, con
  la lista completa de `changedFiles`) y en el paso 3b de `internal/ci/run.go` (base = `last`, con
  `changedFiles(ctx, root, last+".."+head)` completo, no con la salida de `CodeChanges`) y pasar el
  resultado a `Decide`; el paso 3b también entra en `checkCode` (solo validación) si `Policy` no
  está vacía
- [X] T014 [US2] Actualizar `TestCIMainSelectiveRebuild` en `internal/ci/rebuild_main_test.go`:
  un push que cambia `debfactory.version` con rutas de construcción, o `config/`, sin PR
  etiquetada, valida manifiestos, no compara (sin `compare:` en el log) e imprime los avisos; un
  fallo del cliente falso de GitHub al leer PR da `reconstrucción: no se pudieron leer las
  etiquetas … → comparar todo (falla segura)` y compara
- [X] T015 [US2] Agregar a `internal/ci/plan_rebuild_test.go` los casos de política: cambio de
  `lintian` → `Rebuild.Policy == [lintian]` y `Compare` vacío; cambio de `site.app` →
  `Policy` vacío; diferencia de herramienta no calculable (`ToolGit` sin el commit viejo) →
  `Detail` lleno, `All` falso

**Checkpoint**: US1 y US2 funcionan; `go test ./internal/ci/` pasa.

---

## Phase 5: User Story 3 - La comprobación completa a petición (P2)

**Goal**: con `rebuild-all` (o etiquetas ilegibles), PR y `main` comparan todo lo publicado como
hoy.

**Independent Test**: el fixture de US2 con la etiqueta da `Compare` con todo lo publicado y la
línea `reconstrucción: etiqueta rebuild-all → comparar todo`.

- [X] T016 [US3] Agregar a `internal/ci/plan_rebuild_test.go` los casos: etiqueta presente →
  `All`, `Reason == "label"`, `Compare` con todo lo publicado; `PR_LABELS` ilegible →
  `Reason == "label-unreadable"`, `All`
- [X] T017 [US3] Agregar a `internal/ci/rebuild_main_test.go` el caso de PR integrada con la
  etiqueta: compara el nivel 1 publicado y no recompila el nivel 2 en modo hospedado
  (`compare: <pkg> <v>: nivel 2, ya comparado en la PR (GitHub)`)
- [X] T018 [US3] Verificar que `ci matrix` (`internal/ci/matrix.go`) sigue generando los jobs
  `compare` de nivel 2 solo cuando `Rebuild.All`, y que su resumen usa las líneas nuevas; ajustar
  su prueba si busca líneas viejas (`grep -rn "comparar todo\|solo validar" internal/ci/*_test.go`)

**Checkpoint**: las tres historias pasan sus pruebas.

---

## Phase 6: Polish & Cross-Cutting

- [X] T019 [P] Reescribir en `docs/operacion-ci.md` el paso 3 de §3 ("Actualizar la herramienta")
  y la sección "Reconstrucción selectiva y `rebuild-all`": solo la etiqueta compara todo; qué
  dicen los avisos; cuándo poner la etiqueta (armado de `.deb`, verificación de upstream, imágenes
  de prueba, política de contenido) y qué se arriesga sin ella, incluida la restauración con
  `repo rebuild` (research D8; FR-014). Quitar "No hay ninguna forma de omitir la reconstrucción…"
- [X] T020 [P] Agregar en `specs/010-incremental-fast-pipeline/spec.md` la nota "Sustituido por
  specs/012-rebuild-on-demand (FR-002–FR-006)" junto a FR-008, FR-009, FR-010, SC-004, el párrafo
  inicial de la historia 2 y sus escenarios 2 y 4
- [X] T021 [P] Actualizar el comentario de `build-paths.txt` (cabecera) y el de
  `internal/ci/rebuild.go`: la lista ya no decide la reconstrucción, solo alimenta el aviso
- [X] T022 Buscar referencias a los motivos y frases viejas en todo el repositorio
  (`grep -rn "diff-unavailable\|ReasonBuildPaths\|ReasonConfig\|ReasonDiffUnavailable\|solo validar\|comparar todo" --include=*.go --include=*.md --include=*.yml . | grep -v specs/010`) y corregir las que queden
- [X] T023 Ejecutar `gofmt -l .`, `go vet ./...` y `just check`; anotar el tiempo. Confirmar
  (FR-013) que las pruebas de ampliación (`internal/ci/extend_test.go`) y de las acciones
  `rebuild`, `refresh`, `retire` y `site` pasan sin cambiar lo que esperan (`git diff --stat` no
  debe tocar esos archivos de prueba)
- [ ] T024 Tras integrar: PR en `packages` que sube `debfactory.version` y cambia el comentario de
  `ci.code_paths` en `config/debfactory.yaml` ("valida todos los manifiestos y avisa; comparar
  todo solo con rebuild-all (debfactory specs/012)"), con commit firmado; validar el escenario 1
  de `quickstart.md` (SC-001, SC-002) y anotar los tiempos en el PR de debfactory

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 (T002 antes de T003; T003 → T004 → T005).
- US1 (Phase 3) depende de Phase 2.
- US2 (Phase 4) depende de Phase 2; T009/T010 en paralelo; T011 → T013; T012 independiente de
  T011. Puede avanzar en paralelo con US1 salvo T015, que toca el mismo archivo que T006.
- US3 (Phase 5) depende de Phase 2 y de T012 (líneas); T016 después de T015 (mismo archivo).
- Polish depende de todo; T019–T021 en paralelo; T024 después de integrar.

## Parallel Example: User Story 2

```text
T009 internal/ci/policy_test.go
T010 internal/ci/rebuild_test.go (TestRebuildLines)
```

## Implementation Strategy

1. Phase 2 + US1: el cambio de comportamiento central (ya no se compara nada sin etiqueta).
2. US2: avisos completos y política de contenido; sin esto, el mantenedor no sabe cuándo poner la
   etiqueta, así que US1 y US2 se integran juntas en un solo PR (research D9).
3. US3: confirma la etiqueta y la falla segura de etiquetas.
4. Polish: docs, nota en la fase 010, `just check`, PR de `packages`.
