# Tasks: Versiones de seguridad con espera corta

**Input**: los documentos de `specs/016-security-cooldown/`: plan, research D1–D9, data-model,
contracts/pr-seguridad.md, contracts/config-y-manifiesto.md y quickstart.

**Tests**: sí. El proyecto exige pruebas sin servicios reales (`httptest` y fixtures), y el
quickstart define los escenarios.

**Repositorios**: las rutas sin prefijo son de debfactory (`~/Develop/debfactory`). `packages/` es
opentepache/packages (`~/Develop/packages`).

**Organization**: por historia de la spec.
- Fase 2: configuración, manifiesto, modelo de avisos y `Pick` con espera por versión.
- US1: la espera de seguridad y la revisión al cumplir la espera, de punta a punta.
- US2: el PR marcado (título, etiqueta, tabla).
- US3: el resumen del ciclo.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Leer, para ubicar los cambios: `internal/watch/candidate.go` (`Pick`, `Candidate`,
  `Waiting`) y `candidate_test.go`; `internal/forge/watch.go` (`ListReleases`, `ParseReleases`,
  `noteRate`, `rateLimited`) y `watch_test.go`; `internal/ci/watch.go` (`watchState`, `cycle`,
  `finish`, `watchPackage`, `releases`, `propose`, `prBody`) y el servidor falso de
  `internal/ci/watch_test.go`; `internal/ci/doctor.go` (creación de etiquetas, línea ~328);
  `internal/config/config.go` (`Watch`, `CILabels`, `validate`, defectos);
  `internal/manifest/types.go` (`Watch`) y `schema/manifest.v1.schema.json` (`watch`).

---

## Phase 2: Foundational

**Purpose**: lo que bloquea a las tres historias.

- [X] T002 [P] Agregar `SecurityCooldown *Duration \`yaml:"security_cooldown"\`` a `config.Watch`,
  `DefaultWatchSecurityCooldown = 6 * time.Hour` y `SecurityCooldownDuration()` (sin valor: 6 h
  recortado a `CooldownDuration()`) en `internal/config/config.go`. `validate` rechaza
  "`watch.security_cooldown: no puede ser negativo`" y
  "`watch.security_cooldown (72h) no puede ser mayor que watch.cooldown (48h)`" (formato de
  contracts/config-y-manifiesto.md). Agregar `Security string \`yaml:"security"\`` a `CILabels`
  con defecto `security`. Pruebas en `internal/config/config_test.go`: defecto, 0h válido,
  negativo, mayor que cooldown, defecto recortado con `cooldown: 2h`, defecto de la etiqueta.
- [X] T003 [P] Agregar `AdvisoryDB *AdvisoryDB \`yaml:"advisory_db"\`` a `manifest.Watch` con
  `AdvisoryDB{Ecosystem, Package string}` en `internal/manifest/types.go`, y en
  `schema/manifest.v1.schema.json` el objeto `watch.advisory_db` con `additionalProperties: false`,
  `required: [ecosystem, package]`, `ecosystem` enum
  `actions, composer, erlang, go, maven, npm, nuget, other, pip, pub, rubygems, rust, swift` y
  `package` `minLength: 1`. Pruebas en `internal/manifest/load_test.go`: válido, ecosistema
  desconocido, `package` vacío, falta un subcampo.
- [X] T004 [P] Crear `internal/watch/advisory.go`: `Advisory{ID, Severity, Summary, URL string;
  Withdrawn bool; Patched []string}`, `PatchedVersions(text string) []string` (separa por comas,
  quita espacios, `>=`, `>`, `=` y una `v` inicial; descarta vacías o que no empiezan por dígito),
  `inSeries(v, p string) bool` (`v == p`, o p con al menos un punto y v con prefijo
  `p sin su último componente + "."`) y `Fixes(current, v string, advs []Advisory) []Advisory`
  (no retirados, alguna P con `Compare(P, current) > 0`, `Compare(v, P) >= 0` e `inSeries(v, P)`;
  resultado ordenado por ID, sin duplicados). Pruebas de tabla en `internal/watch/advisory_test.go`:
  `v0.172.3`, `0.171.1`, `>= 1.2.3`, `1.2.3, 2.0.1`, vacío, `unknown`; serie `0.172.3` → `0.172.4`
  sí, `0.173.0` no; P sin puntos; aviso retirado; P ≤ current; severidad vacía cuenta.
- [X] T005 Cambiar `Pick` en `internal/watch/candidate.go` a
  `Pick(current, tagTmpl string, ignoreFlag bool, releases []Release, now time.Time,
  wait func(version string) time.Duration) (*Candidate, *Waiting, time.Time)`: la espera de cada
  versión la da `wait`; el tercer valor es el momento más temprano en que alguna versión en espera
  cumplirá la suya (cero si no hay). Agregar `Candidate.Advisories []Advisory`,
  `Waiting.Security bool` y un helper `Constant(d) func(string) time.Duration`. Actualizar la
  llamada en `internal/ci/watch.go` con `watch.Constant(CooldownDuration())` sin cambiar el
  comportamiento, y `internal/watch/candidate_test.go` (casos existentes + `next` y espera por
  versión).

**Checkpoint**: `go test ./internal/watch/ ./internal/config/ ./internal/manifest/ ./internal/ci/`
pasa sin cambios de comportamiento.

---

## Phase 3: User Story 1 - Una versión que corrige un aviso llega el mismo día (P1) 🎯 MVP

**Goal**: una versión de seguridad se propone tras `security_cooldown`; ninguna otra antes de
`cooldown`; los lanzamientos horarios revisan lo que ya cumplió su espera.

**Independent Test**: con el servidor falso, 0.172.3 publicada hace 7 h con aviso → PR; sin aviso
→ en espera; hace 3 h → en espera con `due`; error de avisos → espera normal.

### Tests for User Story 1

- [X] T006 [P] [US1] Pruebas `httptest` en `internal/forge/watch_test.go` para `RepoAdvisories` y
  `GlobalAdvisories` (T008): ruta y parámetros exactos de research D1, ETag y 304, 404 → lista
  vacía, 5xx y JSON roto → error, límite → `RateLimitError`; parseo de `patched_versions` y de
  `first_patched_version` filtrando por el paquete declarado; `withdrawn_at` → `Withdrawn`.
- [X] T007 [P] [US1] Pruebas en `internal/ci/watch_test.go` (servidor falso con los dos endpoints
  de avisos): los escenarios 1–7 de US1 de la spec y las filas de quickstart §1 sobre espera,
  serie, retirados, error de consulta (espera normal, decisión `avisos: error (…)`, issue `watch`
  abierto con paquete y motivo, paquete no pendiente; límite → `avisos: sin presupuesto` sin
  issue; 404 → sin avisos), sin consultas de avisos cuando no hay versiones en espera
  (FR-006, contar peticiones), sin consulta si `rate.Remaining <= rate_reserve` (FR-007), base
  global solo con `advisory_db` y paquete codeberg sin consulta de repositorio. Fixture
  `internal/ci/testdata/watch/hugo-2026-12/` con releases y avisos reales de hugo (SC-005: 0.172.3
  propuesta ~7 h tras publicarse).

### Implementation for User Story 1

- [X] T008 [US1] En `internal/forge/watch.go`: `RepoAdvisories(ctx, repo, etag)` y
  `GlobalAdvisories(ctx, ecosystem, pkg, etag)` con las rutas de research D1 (sin token extra;
  `noteRate` y `rateLimited` como `ListReleases`), y `ParseRepoAdvisories(body)` /
  `ParseGlobalAdvisories(body, ecosystem, pkg)` que devuelven `[]watch.Advisory` con
  `watch.PatchedVersions`.
- [X] T009 [US1] En `internal/ci/watch.go`: `watchState.Advisories map[string]cachedReleases`
  (claves `repo:<upstream>`, `db:<ecosystem>/<package>`) y `w.advisories(ctx, m)` que consulta las
  fuentes que apliquen (repositorio solo si `m.OnGitHub()`, base global solo con
  `m.Watch.AdvisoryDB`), usa y actualiza la caché con ETag y suma `w.advQueries` /
  `w.advNotModified`.
- [X] T010 [US1] En `watchPackage` (`internal/ci/watch.go`): primera pasada de `Pick` con la espera
  normal; si `next` no es cero y queda presupuesto, consultar avisos y repetir `Pick` con
  `wait(v) = SecurityCooldownDuration()` si `watch.Fixes(m.Version, v, advs)` no está vacío, si no
  `CooldownDuration()`; guardar los avisos en `cand.Advisories` y `waiting.Security`. Un error deja la
  espera normal, añade `; avisos: error (<causa>)` a la decisión y llama a `w.cycleErr(m.Name, …)`;
  el límite deja la espera normal y añade `; avisos: sin presupuesto`, sin `cycleErr`; un 404
  equivale a cero avisos.
- [X] T011 [US1] Revisión al cumplir (research D5) en `internal/ci/watch.go`: `watchState.Due
  map[string]time.Time`; al final de `watchPackage`, guardar `min(next, publicación +
  security_cooldown de las versiones que esperan la normal)` o borrar la entrada; en `cycle`, si el
  ciclo completo no venció, tomar los paquetes con `Due <= now`: ninguno → salir como hoy sin
  peticiones; alguno → `git fetch`, `ListOpenPRs` y `watchPackage` solo para ellos con
  `full=false` (no toca `LastCycle`, `Pending` ni issues de límite). Pruebas en
  `internal/ci/watch_test.go`: lanzamiento sin `due` vencido = 0 peticiones; con `due` vencido =
  revisión parcial de ese paquete y `last_cycle` intacto; estado perdido = ciclo completo (FR-016).

**Checkpoint**: US1 completa; los PR de seguridad se abren con el formato actual.

---

## Phase 4: User Story 2 - El PR dice que es de seguridad (P2)

**Goal**: título, etiqueta y tabla de avisos (contracts/pr-seguridad.md).

**Independent Test**: PR de una candidata de seguridad con `(seguridad)`, etiqueta `security` y
tabla; el de una normal, idéntico al de hoy; las cuatro transiciones de "Actualizar un PR".

### Tests for User Story 2

- [X] T012 [P] [US2] Pruebas en `internal/forge/watch_test.go` para `AddLabels` y `RemoveLabel`
  (T014): rutas `POST /repos/{repo}/issues/{n}/labels` y `DELETE …/labels/{name}`, 404 al quitar
  una etiqueta ausente = sin error.
- [X] T013 [P] [US2] Pruebas en `internal/ci/watch_test.go`: cuerpo exacto del ejemplo de
  contracts/pr-seguridad.md (golden), cuerpo de un PR normal sin cambios respecto al de hoy, las
  cuatro transiciones (normal↔seguridad) con la etiqueta puesta o quitada, fallo de la etiqueta =
  PR abierto y error en el ciclo, resumen con `|` y saltos de línea escapado y recortado a 200
  caracteres, severidad vacía = `—`, auto-merge igual con y sin avisos (FR-011), y un PR
  `pr-al-día` que no gana ni pierde la etiqueta aunque aparezca un aviso nuevo.

### Implementation for User Story 2

- [X] T014 [P] [US2] Antes de escribir código, verificar en la documentación de GitHub qué permiso
  de la App exige `POST /repos/{o}/{r}/issues/{n}/labels` sobre un PR y anotarlo en research D8
  (si es *Issues: write*, sumarlo a T019). Después, `AddLabels(ctx, number, labels)` y `RemoveLabel(ctx, number, name)` en
  `internal/forge/watch.go`.
- [X] T015 [US2] En `propose` y `prBody` (`internal/ci/watch.go`): título con ` (seguridad)`, fila
  "Publicada upstream" con `espera de seguridad de <d> cumplida`, sección `### Avisos de seguridad`
  con `| Aviso | Severidad | Resumen |` (GHSA enlazado a su URL, ordenado por ID); poner
  `Cfg.CI.Labels.Security` si la candidata es de seguridad y quitarla si el PR la tiene y la
  candidata no (`pr.HasLabel`).
- [X] T016 [P] [US2] En `internal/ci/doctor.go`: comprobar y crear con `--fix` la etiqueta
  `Cfg.CI.Labels.Security` (color `b60205`, descripción
  "Versión que corrige un aviso de seguridad (detector)"); actualizar
  `internal/ci/doctor_test.go`.

**Checkpoint**: US1 y US2 funcionan juntas.

---

## Phase 5: User Story 3 - El resumen distingue las propuestas de seguridad (P3)

**Goal**: data-model § 6.

**Independent Test**: un ciclo con una propuesta de seguridad, una en espera de seguridad y una
consulta fallida muestra las tres en el resumen.

- [X] T017 [P] [US3] Prueba en `internal/ci/watch_test.go` del resumen (`GITHUB_STEP_SUMMARY`) y de
  la línea final: `pr-abierto #N (seguridad: GHSA-…)`, `en-espera (elegible …, seguridad)`,
  `avisos: error (…)`, `ciclo completo` / `revisión parcial (N paquetes)` y
  `consultas de avisos A (B × 304)`.
- [X] T018 [US3] Implementar en `internal/ci/watch.go` (`say`, `finish`) las decisiones y la línea
  final de la T017.

---

## Phase 6: Polish & entrega

- [X] T019 [P] Documentar en `docs/operacion-ci.md` §6 (detector): la espera de seguridad
  (`watch.security_cooldown`, avisos que cuentan, regla de serie), la revisión al cumplir la espera,
  la etiqueta `security` (`ci doctor --fix`) y `watch.advisory_db`.
- [X] T020 [P] Actualizar `specs/005-upstream-release-watch/spec.md` FR-004a con una nota que
  remita a specs/016 (la espera de seguridad es la excepción).
- [X] T021 `just check` en debfactory; `bin/debfactory ci watch --dry-run --package hugo --root
  ../packages` con `GH_TOKEN=$(gh auth token)` (quickstart §2).
- [ ] T022 PR en debfactory; tras integrarlo, el mantenedor corre `just tool-install` y
  `GH_TOKEN=$(gh auth token) just ci-doctor --fix` (etiqueta `security`).
- [ ] T023 PR en `packages/` con commit firmado: `debfactory.version` y
  `watch.security_cooldown: 6h` con comentario en español en `packages/config/debfactory.yaml`;
  copiar `ci/workflows/*.yml` a `.github/workflows/` solo si cambiaron.

---

## Dependencies & Execution Order

- Fase 1 → Fase 2 (T002, T003, T004 en paralelo; T005 después de T004) → US1 → US2 → US3 →
  Polish.
- US2 necesita `Candidate.Advisories` (T010); US3 necesita las decisiones de US1 y US2.
- Dentro de cada historia, las pruebas se escriben antes y deben fallar.

### Parallel Opportunities

- Fase 2: T002 (config), T003 (manifiesto) y T004 (watch) tocan archivos distintos.
- US1: T006 (forge) y T007 (ci) en paralelo antes de T008–T011.
- US2: T012, T013, T014 y T016 en paralelo; T015 después de T014.
- Polish: T019 y T020 en paralelo.

## Implementation Strategy

1. MVP = Fases 1–3: la espera corta funciona con el PR de siempre.
2. US2: el PR se distingue (lo que el mantenedor ve).
3. US3: el resumen.
4. Entrega en dos PR: debfactory, luego packages (orden de CLAUDE.md).
