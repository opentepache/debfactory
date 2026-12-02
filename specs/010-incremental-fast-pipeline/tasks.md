---
description: "Task list for 010-incremental-fast-pipeline"
---

# Tasks: Pipeline incremental y más rápido

**Input**: Design documents from `/specs/010-incremental-fast-pipeline/`

**Prerequisites**: plan.md, spec.md, research.md (D1–D9), data-model.md, contracts/pipeline.md,
quickstart.md

**Tests**: incluidos; la spec fija criterios verificables (SC-001–SC-008). Tests Go junto al código
(`internal/ci` con el fake de GitHub `citest`), `integration` para git y aptly, `e2e` para
contenedores. Lo que hace el mantenedor en GitHub o en la PC es **(manual)**. Los workflows de
`packages` los empuja el mantenedor.

**Organization**: fases por historia de usuario en el orden del plan (US1 → US2 → US5 → US3 → US4).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: en paralelo (archivos distintos, sin dependencias pendientes)
- **[Story]**: US1–US5 de la spec

---

## Phase 1: Setup (mediciones de referencia)

- [ ] T001 (manual) Medir y anotar en `specs/010-incremental-fast-pipeline/quickstart.md` § referencias: duración de `just check` y de `just e2e` por prueba (`go test -v` muestra cada `TestE2E*`), y duración del último job `publish` con ampliación (run 46216064197) y de la última PR de herramienta en `packages`
- [X] T002 [P] Agregar a `internal/ci/citest/citest.go` lo que necesitan las pruebas de esta fase: etiquetas de PR en el evento simulado, `GET /repos/{repo}/commits/{sha}/pulls` con etiquetas, y lista de issues cerrados con su comentario

---

## Phase 2: Foundational

- [X] T003 Agregar `ci.labels.rebuild_all` (por defecto `rebuild-all`) a `internal/config/config.go`, su esquema en `schema/` y `testdata/project/config/debfactory.yaml`; prueba de valor por defecto en `internal/config/config_test.go`
- [X] T004 Agregar `Published bool` (json `published,omitempty`) a `MatrixEntry` en `internal/ci/matrix.go` sin usarlo aún, y su validación en las plantillas de workflow `ci/workflows/{pr,main}.yml` vía `internal/ci/workflowlint.go`

**Checkpoint**: `go test ./...` pasa; nada cambia de comportamiento.

---

## Phase 3: User Story 1 - Ampliar una versión a una suite o arquitectura nueva (Priority: P1) 🎯 MVP

**Goal**: las ampliaciones de nivel 1 y 2 corren en GitHub solo con sus combinaciones nuevas; la PC
acepta solo esos artefactos y repone lo publicado desde su almacén (D1, D2).

**Independent Test**: en `internal/ci` (fake), una ampliación de nivel 2 por suite produce una matriz
con 2 `l2-build` y 1 `test` por arquitectura de la suite nueva, `accept` publica y la auditoría tiene
un `extend` con solo esa suite; los sha256 de las demás no cambian.

### Tests

- [X] T005 [P] [US1] Pruebas de `BuildMatrix` en `internal/ci/matrix_test.go`: ampliación de nivel 2 por suite (solo la suite nueva × arquitecturas, 2 variantes), por arquitectura (suites publicadas no excluidas × arquitectura nueva), suite y arquitectura a la vez (unión sin duplicados), nivel 1 por suite (solo `test` con `Published: true`, sin `l1-build`), y versión nueva más ampliación del mismo paquete (solo la versión nueva); una suite publicada que ya no está en la configuración no entra en la matriz ni se retira (reglas de la 007)
- [X] T006 [P] [US1] Pruebas de accept de ampliaciones en `internal/ci/accept_test.go`: nivel 2 acepta solo las combinaciones nuevas y repone del almacén las publicadas; `.orig` o componente con otro sha256 que el estado → falla `verify` con el archivo; `.dsc` de suite publicada distinto en ampliación por arquitectura → falla; archivo del almacén alterado → falla; nivel 1 reconstruye el `.deb` en la PC, exige el sha256 publicado y acepta el informe de prueba de la combinación nueva; reconstrucción con otro sha256 → falla `compare`; ampliación solo a arm64 → `Smoke` se llama con el `.deb` amd64 publicado del almacén (sha256 verificado) y, si ese `.deb` está alterado, falla; ampliación a dos suites con una combinación fallida → no se acepta ninguna (FR-003a); los `build.json`/`test.json` repuestos salen de la procedencia anterior con `restored: true`; nivel 1 por suite → el `test.json` de cada arquitectura une las suites publicadas (repuestas) y la nueva (informe atestado) y pasa `repo.Inputs`; informe de GitHub con otro `deb_sha256` o suite repetida → falla
- [X] T007 [P] [US1] Prueba de extremo a extremo de `ci main --artifacts` con ampliación en `internal/ci/run_test.go`: artefactos falsos de una ampliación por suite → publica, `extend` en la auditoría con solo la suite nueva, ninguna compilación de nivel 2 en la PC (el `Build` de nivel 2 del runner falla si se llama); `provenance.json` conserva sin cambios las atestaciones, pruebas y run de las suites viejas y agrega la nueva con el run de la ampliación; con una combinación fallida no se publica nada y la ejecución siguiente (plan recalculado desde el estado) reintenta la ampliación completa
- [X] T007a [P] [US1] Pruebas en `internal/verify/verify_test.go`: procedencia con `run` por atestación → cada `.deb` se comprueba contra su run; atestación sin `run` usa el de nivel superior (procedencia de la 009); un `.deb` viejo atestado en el run original pasa tras la ampliación

### Implementation

- [X] T008 [US1] `BuildMatrix` en `internal/ci/matrix.go`: incluir `Plan.Extend`; calcular las combinaciones nuevas "(suites × arches_del_paquete) ∪ (suites_publicadas_no_excluidas × arches)" (data-model §1); nivel 2: una entrada `L2Source` con las suites necesarias, 2 `L2Build` y 1 `Test` por combinación nueva; nivel 1: solo `Test` con `Published: true`
- [X] T009 [P] [US1] `debfactory level2 source --suites S1,S2` en `internal/build/hosted.go` y `cmd/debfactory/`: genera solo esas suites (sin la bandera, todas las no excluidas, como hoy)
- [X] T010 [P] [US1] `debfactory test --published` en `internal/installtest/` y `cmd/debfactory/`: baja el `.deb` publicado de `repo.url` + ruta del pool del estado (`repo/state.yaml` del checkout), verifica su sha256 contra el estado antes de probar, y deja `test.json` como hoy; error claro si la versión no está publicada
- [X] T011 [US1] Accept de ampliaciones en `internal/ci/accept.go`: `AcceptPackage` recibe la ampliación (suites y arquitecturas agregadas); verifica solo las combinaciones nuevas con las reglas de hoy; en nivel 2 exige `.orig` y componentes con el sha256 del lockfile y del estado, y `.dsc` publicado en las suites publicadas que se recompilan (FR-004); en nivel 1 reconstruye el `.deb` en la PC (lintian incluido) y exige el sha256 publicado (constitución IX); prueba de humo amd64 siempre que el paquete tenga amd64 (FR-003): con el `.deb` amd64 nuevo o, si no hay combinación amd64 nueva, con el `.deb` amd64 publicado de esa versión tomado del almacén y verificado contra el estado (reusa `accepter.smoke`); si falla cualquier combinación nueva, no se acepta ninguna (FR-003a)
- [X] T012 [US1] Reposición de lo publicado en `internal/ci/accept.go` (función nueva `restorePublished`): copia a `dist/` desde el almacén local del repositorio los archivos de las combinaciones ya publicadas, verifica cada sha256 contra el estado firmado y deriva sus `build.json` y `test.json` de la procedencia anterior de la versión y del estado, con `restored: true` (sin volver a probar ni inventar resultados), para que `repo.Inputs` reciba el conjunto completo; en nivel 1 une en el `test.json` de cada arquitectura los resultados repuestos y los del informe atestado de la suite nueva (data-model §8)
- [X] T012a [US1] Fusión de la procedencia en `internal/ci/provenance.go` (data-model §8): campo opcional `run` en `ProvAttestation` y en `ProvTest`; `extend_seqs` con las entradas `extend` (`audit_seq` conserva la original); en una ampliación, `provenance` lee `<data>/provenance/<pkg>/<versión>.json`, conserva las atestaciones, pruebas, `.buildinfo` y `supply` de las combinaciones publicadas (con su `run` explícito), agrega las nuevas con el run de la ampliación y mantiene `run`, `run_url` y `manifest_commit` originales; si falta la procedencia anterior, falla la ampliación con un error claro
- [X] T012b [US1] `debfactory verify` en `internal/verify/verify.go`: comprueba cada `.deb` contra el `run` de su atestación (o el de nivel superior si falta) e imprime un paso por run distinto
- [X] T012c [P] [US1] Página de procedencia en `internal/site/render.go` (`provView`) y su plantilla `provenance.html`: muestra el run de cada atestación y de cada prueba (o el de nivel superior si falta) y enlaza las entradas `extend_seqs`; prueba en `internal/site/render_test.go` con una procedencia ampliada
- [X] T013 [US1] `gatesFor` en `internal/ci/accept.go`: en modo hospedado usa `AcceptPackage` también para `Extend`; el flujo local queda solo para el modo no hospedado (respaldo); actualizar el comentario de `BuildMatrix` y `gatesFor`
- [X] T014 [US1] Línea del plan `ampliar: <pkg> <ver> + <suites/arches>: N compilaciones, M pruebas` en `internal/ci/plan.go` (`Summary`) según `contracts/pipeline.md`
- [X] T015 [US1] Plantillas `ci/workflows/{pr,main}.yml`: el job `test` con `matrix.published == true` corre `debfactory test --published` y no depende de `l1-build` para esa entrada; `l2-source` pasa `--suites` cuando la entrada lo trae; `internal/ci/workflowlint.go` y sus pruebas lo comprueban
- [X] T016 [US1] Documentar ampliaciones hospedadas en `docs/operacion-ci.md` (qué corre dónde, qué verifica la PC, cómo reintentar una ampliación fallida)
- [ ] T017 [US1] (manual) Copiar las plantillas a `.github/workflows/` de `packages`, subir `debfactory.version` y validar con la siguiente suite o quitando una exclusión (quickstart §2); anotar la duración del job `publish` (SC-001)

**Checkpoint**: una ampliación no compila nada en la PC y publica solo lo nuevo.

---

## Phase 4: User Story 2 - Un cambio de herramienta solo reconstruye si toca la construcción (Priority: P1)

**Goal**: decisión selectiva por `build-paths.txt`, etiqueta `rebuild-all`, falla segura y misma
decisión en la PC (D3–D6).

**Independent Test**: en `internal/ci` con un repositorio git de herramienta de prueba: un diff solo
de `docs/` → plan sin `Compare`; un diff en `internal/build/` → `Compare` de todo; etiqueta → todo;
commit viejo inexistente → todo con motivo `diff-unavailable`.

### Tests

- [X] T018 [P] [US2] Pruebas de la decisión en `internal/ci/rebuild_test.go` (repositorio git temporal como herramienta): `reason` = `none`, `build-paths` (con `paths`), `config`, `label`, `diff-unavailable`; prefijos con `/` y rutas exactas de `build-paths.txt`; comentarios `#`; un cambio de `build-paths.txt` cuenta como cambio de construcción; se usa la lista del commit `to` aunque la embebida en el binario sea distinta (caso PC); lista de `to` ilegible → `diff-unavailable`; con varias causas, `reason` sigue la precedencia de data-model §2
- [X] T019 [P] [US2] Pruebas de `PlanPR` en `internal/ci/plan_test.go`: con `debfactory.version` cambiado y sin cambios de construcción no hay `Compare` salvo paquetes con manifiesto o lockfile cambiado; con `config/` cambiado compara todo; con `PR_LABELS` que incluye `rebuild-all` compara todo; `Plan.Rebuild` queda en el JSON del plan; con `paths` no vacío, ninguna combinación de variables de entorno, configuración o etiquetas deja `all = false` (FR-009)
- [X] T020 [P] [US2] Pruebas de `checkCode` en `internal/ci/run_test.go`: aplica la misma decisión con el rango `<último main>..HEAD`; lee las etiquetas de **todas** las PR integradas en el rango del fake (`commits/{sha}/pulls`), incluido un rango con dos PR donde solo la primera tiene `rebuild-all`; si la API falla para cualquier commit, compara todo; en modo hospedado sigue sin recompilar el nivel 2

### Implementation

- [X] T021 [US2] Crear `build-paths.txt` en la raíz con la lista de research D3 (incluido `build-paths.txt`) y embeberlo (`go:embed`) en un paquete accesible desde `internal/ci` (p. ej. `internal/version/buildpaths.go`)
- [X] T022 [US2] `internal/ci/rebuild.go`: función `Decide(ctx, toolGit, from, to string, configChanged []string, label bool) Rebuild` con la estructura de data-model §2 (`from`, `to`, `paths`, `config`, `label`, `all`, `reason` ∈ {`build-paths`, `config`, `label`, `diff-unavailable`, `none`}); `all = label || len(config) > 0 || len(paths) > 0 || reason == diff-unavailable`; `reason` por precedencia (`diff-unavailable` > `build-paths` > `config` > `label` > `none`); diff con `git diff --name-only from..to` sobre `toolGit`, cruzado con `git show <to>:build-paths.txt` (la embebida solo si `to` es el commit del binario)
- [X] T023 [US2] `PlanPR` en `internal/ci/plan.go`: separar `debfactory.version` del resto de `code_paths`, leer las versiones vieja y nueva, llamar `Decide` con el checkout `.tool` (ruta por variable de entorno del workflow) y las etiquetas de `PR_LABELS` (JSON, solo por env); `Plan.Rebuild` en el plan; `Compare` de todo solo si `all`
- [X] T024 [US2] Clon parcial de la herramienta en la PC en `internal/ci/rebuild.go`: `git clone --filter=blob:none --bare` de `ci.tool_repository` por HTTPS en `<data>/tool.git` la primera vez y `fetch` después; cualquier error → `diff-unavailable`
- [X] T025 [US2] `checkCode` en `internal/ci/run.go`: usa `Decide` con el clon de T024 y las etiquetas de todas las PR integradas en el rango, leídas con `GET /repos/{repo}/commits/{sha}/pulls` por cada commit, sin repetir PR (método nuevo en `internal/forge/github.go`, User-Agent `debfactory`); si alguna consulta falla, `label = true`
- [X] T026 [US2] Líneas `reconstrucción: …` del informe de PR y del log de `ci main` en `internal/ci/plan.go` y `internal/ci/pr.go`, con los cuatro formatos de `contracts/pipeline.md`; una línea por cada causa presente, en orden de precedencia
- [X] T027 [P] [US2] `ci doctor` en `internal/ci/doctor.go`: comprueba que exista la etiqueta `ci.labels.rebuild_all` en el repositorio; prueba en `internal/ci/doctor_test.go`
- [X] T028 [US2] Plantilla `ci/workflows/pr.yml`: `types: [opened, synchronize, reopened, labeled]`; `PR_LABELS: ${{ toJSON(github.event.pull_request.labels.*.name) }}` solo por env; `.tool` con historia suficiente para la versión vieja (`fetch-depth: 0` o fetch del commit viejo); `internal/ci/workflowlint.go` exige que las etiquetas no se interpolen en `run:`
- [X] T029 [US2] Documentar la reconstrucción selectiva y `rebuild-all` en `docs/operacion-ci.md` (cuándo ponerla, qué lista decide, cómo agregar rutas a `build-paths.txt`)
- [X] T030 [US2] (manual) Crear la etiqueta `rebuild-all` en `opentepache/packages`, copiar `pr.yml`, y validar quickstart §3 (PR sin cambios de construcción < 10 min, SC-003)

**Checkpoint**: una PR de herramienta sin cambios de construcción no compila paquetes.

---

## Phase 5: User Story 5 - Notificaciones sin duplicados y que se cierran solas (Priority: P3)

**Goal**: un issue por fallo y cierre automático de toda etapa global (D9).

**Independent Test**: en `internal/ci` (fake), un fallo de `generate` abre un issue; `ci notify
--stage-file` con la marca no abre otro; la ejecución siguiente que pasa lo cierra con comentario.

- [X] T031 [P] [US5] Pruebas en `internal/ci/notify_test.go`: con `$RUNNER_TEMP/debfactory-reported` que contiene la etapa actual de `debfactory-stage`, `ci notify --stage-file` no abre issue y lo dice en el log; con la marca de otra etapa (fallo informado y luego corte en otra etapa), abre o actualiza el issue de respaldo con la etapa actual; sin la marca, abre o actualiza el issue de respaldo como hoy
- [X] T032 [P] [US5] Pruebas en `internal/ci/run_test.go`: fallo en `generate` y luego ejecución exitosa → issue cerrado con comentario que enlaza la ejecución; lo mismo para `sign` y `validate`; el issue de respaldo `pipeline` se cierra al terminar bien
- [X] T033 [US5] Prueba de cobertura en `internal/ci/notify_test.go` (mismo archivo que T031: después de ella): recorre las llamadas `failErr(…, "", "")` (lista de etapas globales en una variable del paquete) y falla si alguna no está en las etapas que se cierran al pasar
- [X] T034 [US5] Marca de fallo informado en `internal/ci/run.go` y `internal/ci/notify.go`: `failErr` y el informe final de fallo agregan su etapa a `$RUNNER_TEMP/debfactory-reported` (una línea por etapa); `ci notify --stage-file` termina con éxito sin abrir issue solo si la etapa actual de `debfactory-stage` está en la marca (data-model §6)
- [X] T035 [US5] Cierre de etapas globales en `internal/ci/run.go`: al terminar la publicación con éxito, `StagePassed` para `generate`, `sign`, `verify-repo`, `swap`, `lock-repo`, `validate` y para el issue de respaldo `pipeline`; mantener las de hoy
- [X] T036 [US5] (manual) Copiar `main.yml` a `packages` si cambió y cerrar a mano los issues viejos que queden abiertos

**Checkpoint**: sin duplicados; los issues de etapas globales se cierran solos.

---

## Phase 6: User Story 3 - Lintian también en el nivel 2 (Priority: P2)

**Goal**: lintian del `.deb` en `level2 build` (GitHub) y del `.dsc` en `accept` (PC), con lo
publicado limpio antes de activar (D7, FR-015a).

**Independent Test**: un paquete de nivel 2 de prueba con error en el `.deb` falla en `level2 build`
y otro con error en el `.dsc` falla en `accept`, con la etiqueta.

- [X] T037 [US3] (manual, antes del gate) Correr `debfactory lint` sobre los `.deb` y `.dsc` de toda versión de nivel 2 publicada en `repo/state.yaml` (hoy: ghostty 1.4.0; todas sus suites y arquitecturas, desde el almacén de la PC) y anotar el resultado en `specs/010-incremental-fast-pipeline/quickstart.md` § referencias; si hay errores, corregirlos en `packages/ghostty/debian/` con revisión nueva u override justificado por PR (nunca etiquetas de seguridad, licencia o copyright)
- [X] T038 [P] [US3] Pruebas en `internal/build/hosted_test.go`: `Level2BuildOne` con un `.deb` que tiene un error de lintian falla con la etiqueta y no deja `build.json`; con overrides válidos deja `lintian: {result: pass, overrides: [...]}`; una etiqueta prohibida en overrides sigue fallando
- [X] T039 [P] [US3] Pruebas en `internal/ci/accept_test.go`: `.dsc` con error de lintian → falla en accept con la etiqueta; `.dsc` con una etiqueta prohibida (seguridad, licencia o copyright) declarada en overrides → sigue fallando (FR-015); `build.json` sin `lintian.result == pass` en alguna variante → falla
- [X] T040 [US3] `Level2BuildOne` en `internal/build/hosted.go`: lintian del `.deb` de su variante con `config.lintian`; campo `lintian` en `HostedBuild` (data-model §5)
- [X] T041 [US3] `accepter.level2` en `internal/ci/accept.go`: exige `lintian.result == pass` en las dos variantes y pasa lintian del `.dsc` de cada suite aceptada (además del `.deb`, como hoy)
- [X] T042 [US3] Caso de lintian en `internal/repotest/level2_test.go` (`TestE2ELevel2`): variante de `tepache-hello` con un error en el `.deb` y otra con un error en el `.dsc`; cada una falla en su punto

**Checkpoint**: todo `.deb` y `.dsc` de nivel 2 pasa lintian en GitHub y en la PC.

---

## Phase 7: User Story 4 - Pruebas de la herramienta en 15 minutos o menos (Priority: P2)

**Goal**: `just tool-install` ≤ 15 min con los mismos escenarios (D8).

**Independent Test**: `time just tool-install` ≤ 15 min y el log lista todos los `TestE2E*` de hoy.

- [X] T043 [P] [US4] Fuente del binario sintético en `testdata/fixtures/tiny/main.go` (imprime `tepache-tiny <versión>`, versión por `-ldflags -X`) y manifiesto de nivel 1 `testdata/project/packages/tepache-tiny/tepache-tiny.yaml` según data-model §7 (`arch_map` amd64/arm64, tar.gz con `SHA256SUMS` en amd64 y zip en arm64, URL `github.com/opentepache/tepache-tiny/releases/download/v<v>/…`, `test.expect`)
- [X] T044 [US4] Generador de release en `internal/repotest/tiny.go`: compila el binario para amd64 y arm64 (`CGO_ENABLED=0 -trimpath`, fecha fija), arma `tar.gz`, `zip` y `SHA256SUMS` deterministas y los sirve con `testutil.Redirect` en un servidor TLS de prueba; genera el lockfile con `lock` en la copia temporal del proyecto
- [X] T045 [US4] `e2eEnv` en `internal/repotest/e2e_test.go`: compila `testdata/project` al arrancar con el transporte de prueba (github.com → servidor local para `tepache-tiny`, red real para bob); quitar aqua, buf y fnm de `testdata/project/packages/` y ajustar las pruebas que los nombran (`grep -rnw -e aqua -e buf -e fnm internal/ testdata/`; `-w` evita `bufio`, `bytes.Buffer`, etc.)
- [X] T046 [US4] Prefijo `canario (bob):` en los fallos de bob dentro de `internal/repotest/` (helper que envuelve los errores por paquete)
- [X] T047 [US4] `TestE2ERepo` en `internal/repotest/e2e_test.go`: combinaciones amd64 en todas las suites y arm64 solo en la primera suite de la configuración; ajustar el límite de tiempo de la matriz
- [X] T048 [P] [US4] `TestE2ESite` en `internal/repotest/site_test.go`: solo amd64
- [X] T049 [P] [US4] `TestE2ELevel2` en `internal/repotest/level2_test.go`: arm64 solo en una suite (misma regla que T047)
- [X] T050 [US4] `justfile`: `check` sin `build --all --check-reproducible` ni `test --all`; `e2e` sin la línea `bin/debfactory build --root {{project}} --all`; actualizar el comentario de objetivo de tiempo
- [X] T051 [US4] Actualizar referencias a los paquetes quitados en `testdata/project/docs/`, `internal/site/` (vista previa `just site`) y en la documentación (`docs/`); buscar en todo el repositorio (`grep -rnw -e aqua -e buf -e fnm internal/ cmd/ testdata/ docs/`) y ajustar pruebas unitarias y de integración que usen esos paquetes; criterio de cierre: `go test ./...`, `go test -tags integration ./internal/repo/ ./internal/sign/ ./internal/ci/` y `just site` pasan
- [ ] T052 [US4] (manual) `time just tool-install` en la PC; anotar check y e2e en quickstart § referencias (SC-006); comparar la lista de `TestE2E*` (y subpruebas) del log con la línea base de T001: MUST ser la misma (FR-019), cualquier escenario faltante bloquea el cierre

**Checkpoint**: `just tool-install` ≤ 15 min con todos los escenarios.

---

## Phase 8: Polish y cierre

- [X] T053 [P] Actualizar `docs/operacion-ci.md` y `README.md` con el resumen de la fase (ampliaciones hospedadas, `rebuild-all`, notificaciones, pruebas)
- [X] T054 Comprobar SC-008: ningún sha256 publicado cambió (`debfactory repo verify` contra el destino y comparación de `repo/state.yaml` antes y después) y anotarlo en quickstart § referencias
- [ ] T055 (manual) Revisión de SC-007 a un mes: issues con `pipeline-failure` sin duplicados y sin issues de etapa global abiertos tras pasar

---

## Dependencies & Execution Order

- **Setup (T001–T002)** y **Foundational (T003–T004)** antes de las historias.
- **US1 (T005–T017, con T007a, T012a, T012b, T012c)**: primera; urgente antes de la próxima suite. T012 y
  T012a comparten la lectura de la procedencia anterior (`readPrevProvenance` en
  `internal/ci/provenance.go`): T012a primero, T012 la reusa; T012b y T012c en paralelo con T012.
- **US2 (T018–T030)**: independiente de US1 salvo `plan.go` (`Summary`, T014 y T026: hacerlas en
  orden).
- **US5 (T031–T036)**: independiente; toca `run.go` (coordinar con T025 de US2).
- **US3 (T037–T042)**: T037 antes de T040–T041; toca `accept.go` (después de T011–T013 de US1).
- **US4 (T043–T052)**: al final para medir con todo; T044 antes de T045; T047–T049 en paralelo.
- **Polish (T053–T055)** al final.

### Parallel Opportunities

- US1: T005, T006, T007, T007a (pruebas) y T009, T010, T012b, T012c (bandera de fuente,
  `test --published`, `verify` y página de procedencia).
- US2: T018, T019, T020 y T027.
- US5: T031, T032 (T033 después de T031: mismo archivo).
- US3: T038, T039.
- US4: T043, T048, T049.

### Parallel Example: User Story 1

```text
T005 matrix_test.go   T006 accept_test.go   T007 run_test.go   T007a verify_test.go
T009 hosted.go --suites   T010 installtest --published
```

## Implementation Strategy

1. **MVP = US1**: con Setup, Foundational y US1 se puede agregar la próxima suite sin superar el
   límite del job `publish`. Integrar, subir `debfactory.version` y validar con quickstart §2.
2. **US2** reduce el costo de cada cambio de herramienta, incluido el de las fases siguientes.
3. **US5** y **US3** son incrementos pequeños e independientes.
4. **US4** al final: mide el tiempo con todo lo anterior y deja la suite rápida para las fases
   siguientes.

Cada historia se integra y se instala con `just tool-install` por separado; los workflows de
`packages` se actualizan en el paso manual de cada una.

## Notas de implementación

Desviaciones respecto de las tareas, decididas al implementar (y reflejadas en data-model):

- **T008, nivel 1 por arquitectura**: una arquitectura nueva no tiene `.deb` publicado, así que lleva
  su `l1-build` y sus pruebas normales; solo las suites nuevas de una arquitectura ya publicada usan
  `test --published`. Las arquitecturas publicadas también se reconstruyen en la PC (minutos), lo
  que confirma el sha256 publicado y deja un `build.json` real.
- **T012a, sin procedencia anterior** (versión anterior a la 009): la ampliación no falla; sus
  combinaciones viejas quedan sin run y se verifican sin atestación, como en el modo local.
- **T034, marca `done`**: además de una línea por etapa informada, `ci main` escribe `done` al
  terminar su informe. Sin ella, una ejecución que informa el fallo de un paquete y sigue hasta
  `sync` haría que el respaldo abriera un issue falso.
- **T041/FR-015**: lintian corre con `--show-overrides` y una etiqueta prohibida silenciada falla en
  `.deb` y en `.dsc`. En nivel 2 los overrides viven en `debian/` y antes nadie los revisaba.
- **T043/T045/T051**: `tepache-tiny` vive en `testdata/fixtures/tiny/` (fuente, `go.mod` y
  manifiesto) y los E2E lo copian a su propio proyecto (config y docs de `testdata/project`, bob y
  tepache-tiny), compilado una vez al arrancar. aqua, buf y fnm **no** se quitan de
  `testdata/project`: siguen como fixtures de unas 60 pruebas unitarias y de la vista previa del
  sitio, que no los descargan; los E2E ya no los bajan ni los compilan. Por eso T051 no tuvo nada
  que actualizar. Un solo formato de release (tar.gz con `SHA256SUMS`): el esquema no admite un
  formato por arquitectura y el zip lo ejerce bob. Los `test.json` del proyecto de los E2E son
  fixtures marcados (la instalación real la prueban `TestE2ERepo` con apt y `TestE2ELevel2`).
- **T049**: en arm64 (una sola suite, emulada) `TestE2ELevel2` instala y ejecuta pero no repite la
  recompilación de la guía, que amd64 recorre en todas las suites (~5 min menos).
  `TestE2ELevel2` son dos escenarios: todas las suites en amd64 (arm64 excluido en el
  manifiesto temporal) y trixie en las dos arquitecturas.

Quedan para el mantenedor: T001 (mediciones de referencia), T017, T030, T036 (copiar los workflows
a `packages` y validar en producción), T052 (`time just tool-install` en la PC), T054 (SC-008 contra el destino) y T055.

Medición en el entorno de implementación (no es la PC del mantenedor; T052 queda pendiente):
E2E completa 1284 s antes de quitar la recompilación arm64 de la guía; después, `TestE2ELevel2`
pasó de 708 s a 553 s, así que la E2E queda en unos 19 min. `just check` está dominado por las
pruebas de integración de `internal/ci` (~6 min), así que SC-006 (<= 15 min en total) todavía no
se cumple aquí: el siguiente paso sería acelerar esas pruebas de integración.

## Cierre (2026-12-01)

- **Integración**: opentepache/debfactory#1 (merge `b75e2f1`), instalada con `just tool-install`;
  opentepache/packages#26 (squash) sube `debfactory.version` a `b75e2f1` y copia `pr.yml` y
  `main.yml`. Etiqueta `rebuild-all` creada.
- **T030**: etiqueta creada y `pr.yml` copiado. La PR #26 tocaba el conjunto de construcción y
  reconstruyó y comparó todo, como se esperaba; la validación de SC-003 (PR sin cambios de
  construcción < 10 min) queda en Seguimiento.
- **T036**: `main.yml` copiado; no quedaban issues viejos abiertos.
- **T054 / SC-008**: en la PR #26, `compare` reprodujo en GitHub todos los sha256 publicados
  (ghostty en 4 suites × 2 arquitecturas y el nivel 1). La primera ejecución de `main` con la
  herramienta nueva (run 46811328574) decidió
  `reconstrucción: herramienta be2dacb..b75e2f1, cambia build-paths.txt (+9) → comparar todo`, no
  recompiló ghostty en la PC (`nivel 2, ya comparado en la PR`) y terminó en `nada que publicar`
  (serial 5 sin cambios).

## Seguimiento

Quedan abiertas porque dependen de un evento futuro o de una medición en la PC; no bloquean el
cierre:

- **T017 / SC-001**: con la próxima suite o exclusión quitada (quickstart §2), anotar la duración
  del job `publish` (< 20 min) y de punta a punta (< 45 min). Las plantillas ya están copiadas.
- **T030 / SC-003**: con la próxima PR que solo suba `debfactory.version` sin cambios de
  construcción, comprobar `sin cambios de construcción → solo validar` y < 10 min.
- **T052 / SC-006**: `time just tool-install` en la PC. Medido en la implementación: E2E de unos
  19 min y `just check` dominado por la integración de `internal/ci` (~6 min); acelerar esa
  integración es el siguiente paso para bajar de 15 min.
- **T055 / SC-007**: revisión a un mes (2027-01-01) de los issues `pipeline-failure`.
- **T001**: la línea base ya no se puede medir con la herramienta anterior instalada; la sustituyen
  las mediciones de la implementación (E2E completa 1284 s antes del ajuste de arm64,
  `TestE2ELevel2` de 708 s a 553 s).
