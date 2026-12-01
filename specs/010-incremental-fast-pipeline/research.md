# Research: Pipeline incremental y más rápido

**Fase**: 010 | **Fecha**: 2026-11-29 | **Spec**: [spec.md](spec.md)

Decisiones tomadas leyendo el código en `b281984` (fase 009 completa). Cada una con su motivo y lo
que se descartó.

## D1. Las ampliaciones entran a la matriz hospedada

**Estado actual**: `BuildMatrix` (`internal/ci/matrix.go`) solo toma `Plan.Publish`, `Plan.Test` y
`Plan.Compare`; las ampliaciones (`Plan.Extend`) quedan fuera a propósito y `gatesFor`
(`internal/ci/accept.go`) las manda al flujo local (`gatesMode` con `hosted=false`), que compila el
paquete completo (todas las suites y arquitecturas, arm64 emulado) y lo prueba en todas sus
arquitecturas. `BuildMatrix` ya sabe filtrar suites con `a.Reason == Extend`, pero no
arquitecturas.

**Decision**: `BuildMatrix` incluye `Plan.Extend` y calcula las **combinaciones nuevas** de cada
ampliación: (suites nuevas × todas las arquitecturas del paquete) ∪ (suites ya publicadas no
excluidas × arquitecturas nuevas), sin duplicados.

- Nivel 2: `l2-source` una vez (genera solo las suites que hacen falta: las nuevas y, en una
  ampliación por arquitectura, las publicadas que se compilan), `l2-build` dos variantes por
  combinación nueva y `test` por combinación nueva.
- Nivel 1: sin `l1-build`; un job `test` por combinación nueva que baja el `.deb` publicado del
  repositorio APT público (`repo.url` + ruta del pool del estado) y verifica su sha256 contra el
  estado de la base antes de probarlo.

`gatesFor` usa `AcceptPackage` también para `Extend` en modo hospedado; el flujo local queda solo
para el modo no hospedado (respaldo, constitución IX).

**Rationale**: un solo camino hospedado, arm64 nativo y la PC sin compilar; el tiempo de la
ampliación pasa a depender del número de combinaciones nuevas, no del total.

**Alternatives considered**: mantener el nivel 1 en la PC (ya es incremental) — descartado por el
clarify (un solo camino); compilar la ampliación de nivel 2 en la PC solo para la suite nueva —
descartado: arm64 emulado de ghostty tarda ~1 h.

## D2. La PC acepta solo lo nuevo y repone lo publicado desde el almacén

**Estado actual**: `AcceptPackage` exige los artefactos de todas las suites no excluidas, y
`repo.Inputs` exige en `dist/` los archivos de todas las suites (`.deb`, `build.json`, `test.json`;
en nivel 2 también fuente y `.buildinfo`).

**Decision**: `AcceptPackage` recibe la ampliación (suites y arquitecturas agregadas) y:

1. verifica solo las combinaciones nuevas con las mismas reglas que hoy (atestación de workflow y
   commit, doble compilación idéntica, `build.json` coherente, informe de prueba que probó ese `.deb`,
   lintian de los `.deb` y del `.dsc` nuevos) y hace siempre la prueba de humo amd64 en la PC
   (constitución IX): con un `.deb` amd64 nuevo si lo hay y, si no (p. ej. ampliación solo a arm64),
   con el `.deb` amd64 ya publicado de esa versión, tomado del almacén tras verificar su sha256
   contra el estado (reusa `accepter.smoke`, primera suite no excluida); si cualquier combinación
   nueva falla, no se publica ninguna (FR-003a);
2. en nivel 2, exige que el `.orig` y sus componentes del artefacto de fuente tengan el sha256 del
   lockfile **y** del estado publicado, y que el `.dsc` de cada suite ya publicada que se recompila
   (ampliación por arquitectura) sea el publicado (sha256 del estado);
3. repone en `dist/` los archivos ya publicados desde el almacén local del repositorio (los mismos
   que usa `repo rebuild`), verificando cada sha256 contra el estado firmado; los metadatos
   (`build.json`, `test.json`) de las combinaciones publicadas se derivan de la procedencia anterior
   de la versión (resultados de prueba reales de la publicación original) y del estado, marcados
   `restored: true`, sin volver a probar; en nivel 1, el `test.json` de cada arquitectura une los
   resultados repuestos de las suites publicadas con el informe atestado de la suite nueva
   (data-model §8), porque `repo.Inputs` exige que cubra todas las suites;
4. fusiona la procedencia (data-model §8): hoy `BuildProvenance` regenera `provenance.json` desde
   `dist/` con un solo `run`, y `debfactory verify` comprueba todos los `.deb` contra ese run; tras
   una ampliación, los `.deb` viejos quedarían asociados al run de la ampliación y su verificación
   fallaría. La procedencia ampliada conserva las entradas anteriores y agrega las nuevas, cada
   atestación con su `run`, y `verify` usa el run de cada atestación.

`repo.Inputs` no cambia de contrato: sigue exigiendo el conjunto completo en `dist/`.

**Rationale**: la auditoría (`extendEntry`, `OpExtend`) ya rechaza una ampliación que cambie un
archivo publicado; reponer desde el almacén verificado mantiene `Inputs` y `Publish` igual y la
regla "nada sin verificar llega a `dist/`".

**Alternatives considered**: que `Inputs` acepte un `dist/` parcial — más superficie de cambio en
el generador del repositorio y en sus pruebas; bajar lo publicado desde R2 — innecesario, la PC
tiene el almacén.

## D3. Conjunto de construcción en la herramienta

**Estado actual**: `ci.code_paths` del repositorio de paquetes (`config/`, `debfactory.version`): si
cambia alguno, `PlanPR` compara todo lo publicado.

**Decision**: un archivo versionado en la herramienta, `build-paths.txt` en la raíz de
`opentepache/debfactory`, embebido en el binario, con una ruta o prefijo por línea (comentarios con
`#`). Contenido inicial: `internal/build/`, `internal/srcbuild/`, `internal/srcpkg/`, `internal/pkg/`,
`internal/assemble/`, `internal/lock/`, `internal/fetch/`, `internal/license/`, `internal/lint/`,
`internal/zon/`, `internal/supply/`, `internal/manifest/`, `internal/container/`,
`internal/installtest/`, `internal/config/`, `schema/`, `go.mod`, `go.sum`, `build-paths.txt`.
Las imágenes de compilación y prueba se generan desde `internal/build`, `internal/installtest` y
`internal/lint`, que ya están en la lista.

Cuando el diff del repositorio de paquetes incluye `debfactory.version` (y ningún otro
`code_paths`), la herramienta nueva calcula `git diff --name-only <vieja>..<nueva>` en su propio
checkout (`.tool`, que el workflow ya clona; se profundiza el fetch hasta la versión vieja) y lo cruza
con el `build-paths.txt` de la versión nueva, leído con `git show <nueva>:build-paths.txt` (en la PC
el binario que decide puede no ser la versión nueva; la copia embebida solo vale si coincide). Si
ningún archivo coincide, `PlanPR` no agrega `Compare`. Si cambia `config/` u otro `code_paths`, se
compara todo como hoy. Si coinciden varias causas, `reason` toma la de mayor precedencia y el
informe lista todas (data-model §2).

**Rationale**: decisión por rutas, conservadora y explicable en un párrafo (constitución IX); la
lista vive junto al código que describe y viaja con cada versión.

**Alternatives considered**: analizar dependencias de paquetes Go (`go list -deps`) — más preciso
pero opaco y fácil de romper; usar la API de comparación de GitHub — límite de 300 archivos y una
llamada más; ponerlo en `config/` del repositorio de paquetes — se desincroniza de la herramienta.

## D4. Etiqueta `rebuild-all`

**Decision**: el workflow `pr.yml` de paquetes agrega `types: [opened, synchronize, reopened,
labeled]` y pasa a la herramienta las etiquetas del evento (`github.event.pull_request.labels.*.name`
por variable de entorno, nunca interpoladas en el script). Con `rebuild-all`, `PlanPR` compara todo.
Un evento `labeled` de otra etiqueta no cambia el plan (la ejecución se repite igual; la
concurrencia `pr-<n>` cancela la anterior). El nombre de la etiqueta va en `ci.labels.rebuild_all`
(por defecto `rebuild-all`); `ci doctor` comprueba que exista.

**Rationale**: GitHub vuelve a ejecutar la PR al etiquetar; leer la etiqueta del evento no necesita
API ni permisos.

## D5. Falla segura del diff

**Decision**: si `git` no encuentra la versión vieja (commit inexistente, historia reescrita) o el
fetch falla, `PlanPR` compara todo y el informe dice `reconstrucción completa: no se pudo comparar
<vieja>..<nueva> (<motivo>)`. La decisión se guarda en el plan (`Plan.Rebuild`, ver data-model §2).

## D6. Publicación en `main`

**Estado actual**: `checkCode` (paso 3b de `ci main`) recompila y compara el nivel 1 en la PC cuando
cambia `code_paths`, y en modo hospedado se salta el nivel 2 (be2dacb).

**Decision**: `checkCode` aplica la misma función de decisión que `PlanPR` (D3, D5) con el rango
`<último main publicado>..HEAD`. Para el diff de la herramienta, la PC mantiene un clon parcial
(`git clone --filter=blob:none`, solo lectura, por HTTPS) de `ci.tool_repository` en
`<data>/tool.git` y lo actualiza con `fetch` antes de comparar; la decisión no se toma de un
artefacto de GitHub (la PC decide por sí misma qué verificar). La etiqueta `rebuild-all` se lee de
**todas** las PR integradas en el rango (puede haber varias si una ejecución de `main` falló o se
canceló): para cada commit del rango, `GET /repos/{repo}/commits/{sha}/pulls` (solo lectura), sin
repetir PR; basta una con la etiqueta. Si alguna consulta falla, se toma como presente (falla
segura).

**Rationale**: la verificación independiente de la PC (constitución IX) no depende de lo que GitHub
diga que cambió; el clon parcial pesa unos MB y la consulta es de solo lectura.

**Alternatives considered**: tomar la decisión del job `plan` de GitHub como artefacto atestado —
haría que GitHub decida qué verifica la PC.

## D7. Lintian del nivel 2

**Estado actual**: `Level2Source` (GitHub) pasa lintian al `.dsc` de cada suite; `Level2BuildOne`
(GitHub) no pasa lintian; `accepter.level2` (PC) pasa lintian al `.deb` de la variante 0, no al
`.dsc`. El flujo local (`build/level2.go`) pasa los dos.

**Decision**: `Level2BuildOne` pasa lintian al `.deb` de su variante (las dos variantes son
idénticas si pasan la comparación, pero cada job es independiente) y deja el resultado en
`build.json` (`lintian: pass` y overrides aplicados). `accepter.level2` agrega lintian del `.dsc` de
cada suite aceptada. Misma política (`config.lintian`, etiquetas prohibidas de silenciar).

Antes de activar el gate (FR-015a) se corre `debfactory lint` sobre los `.deb` y `.dsc` publicados de
ghostty (la tarea lo registra en el PR); los errores se corrigen con revisión nueva u override
justificado.

## D8. Pruebas de la herramienta

**Estado actual** (~38 min): `just check` corre `build --all --check-reproducible` y `test --all`
sobre `testdata/project` (aqua, bob, buf, fnm × 6 suites × 2 arquitecturas, arm64 emulado);
`just e2e` vuelve a compilar `--all` y corre `TestE2E{Repo,Site,…}` con la matriz completa.

**Decision**:

1. `just check`: quita `build --all` y `test --all` (queda gofmt, vet, unit, integración, ci-lint y
   `validate`).
2. `TestE2ERepo`: amd64 en todas las suites, arm64 solo en la primera suite de la configuración
   (trixie en `testdata/project`). `TestE2ESite`: solo amd64. `TestE2ELevel2`: misma regla que
   `TestE2ERepo` (arm64 en una suite), por ser la mayor fuente de emulación.
3. Paquete sintético `tepache-tiny` (nivel 1) en `testdata/project/packages/`: fuente Go mínima en
   `testdata/fixtures/tiny/`; el E2E compila los binarios (amd64 y arm64, `CGO_ENABLED=0
   -trimpath`, fecha fija), arma un `tar.gz` con `SHA256SUMS` y un `zip`, los sirve con el servidor
   TLS de prueba (`testutil.Redirect`, como `TestE2ELevel2`) en la URL `github.com` del manifiesto, y
   genera el lockfile con `lock` antes de compilar. aqua, buf y fnm salen de `testdata/project`; bob
   queda como canario real.
4. La compilación de `testdata/project` pasa de la línea `bin/debfactory build --all` de `just e2e`
   al arranque del E2E (`e2eEnv`), con el transporte de prueba.

Un fallo del canario se informa con el prefijo `canario (bob):` para distinguirlo de la herramienta.

**Rationale**: la matriz suite × arquitectura de paquetes reales ya corre en GitHub con arm64 nativo;
el E2E prueba la herramienta. Estimación: check ~3 min, E2E ~9-11 min.

**Alternatives considered**: binario de prueba versionado en `testdata` — atado a una versión de Go y
con sha256 fijos que cambian al recompilar; un script de shell como "binario" — no ejerce el mapeo de
dependencias ELF.

## D9. Notificaciones

**Estado actual**: `setStage` escribe `$RUNNER_TEMP/debfactory-stage`; el paso `if: failure()` de
`main.yml` llama `ci notify --stage-file` siempre que `ci main` sale con error, aunque ya haya
abierto su issue. `StagePassed` se llama para `state`, `audit`, `sync`, `site`, `compare`, `plan`,
`expiry` y `state-pr-age`, pero no para `generate`, `sign` ni `validate`, que también abren issues
globales.

**Decision**:

1. Cuando `ci main` notifica un fallo (cualquier `failErr` o informe final), agrega la etapa
   informada a `$RUNNER_TEMP/debfactory-reported`; `ci notify --stage-file` termina sin abrir issue
   solo si la etapa actual de `debfactory-stage` está en la marca, y lo dice en el log. Si la
   ejecución murió en otra etapa después de informar (corte, timeout, pánico), el respaldo abre o
   actualiza su issue con esa etapa: una marca de sí/no ocultaría ese segundo fallo (constitución
   VIII). Cuando `ci main` termina su propio informe escribe además `done`, y el respaldo no abre
   nada (data-model §6).
2. Al terminar la publicación con éxito, `ci main` llama `StagePassed` para cada etapa global de la
   publicación: `generate`, `sign`, `verify-repo`, `swap`, `lock-repo`, `validate` (además de las de
   hoy). El issue de respaldo (`pipeline`) se cierra cuando una ejecución de `main` termina bien.
3. Una prueba recorre `report.Stage` y falla si una etapa que `failErr` usa con paquete vacío no
   tiene su `StagePassed`.

**Rationale**: corrige #19 y #20 sin cambiar el formato de los issues.
