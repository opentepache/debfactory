# Data Model: Pipeline incremental y más rápido

**Fase**: 010 | **Spec**: [spec.md](spec.md) | **Research**: [research.md](research.md)

No cambia el formato de manifiestos, lockfiles, estado (`repo/state.yaml`) ni auditoría
(`repo/audit.jsonl`). Cambian estructuras internas del plan y de la matriz, se agrega un archivo
a la herramienta y `provenance.json` gana un campo opcional compatible (§8).

## 1. Ampliación (`AffectedPackage` con `Reason: extend`)

Ya existe (`internal/ci/plan.go`). Campos usados:

| Campo | Tipo | Regla |
|-------|------|-------|
| `package`, `version` | string | versión publicada en el estado de referencia |
| `suites` | []string | suites agregadas (configuradas, no excluidas, sin publicar) |
| `arches` | []string | arquitecturas agregadas (exclusión quitada) |

Al menos uno de `suites` o `arches` MUST ser no vacío (la auditoría ya lo exige).

**Combinaciones nuevas** (derivado, no se guarda):
`(suites × arches_del_paquete) ∪ (suites_publicadas_no_excluidas × arches)`, sin duplicados.
Si la misma ejecución publica una versión nueva del paquete, la ampliación no se planifica (como hoy).

## 2. Decisión de reconstrucción (`Plan.Rebuild`, nuevo)

Se agrega al plan de `pr` y al de `main` (paso 3b) y se imprime en el informe.

| Campo | Tipo | Regla |
|-------|------|-------|
| `from`, `to` | string | commits de la herramienta (vacíos si `debfactory.version` no cambió) |
| `paths` | []string | archivos de la herramienta que coinciden con el conjunto de construcción |
| `config` | []string | archivos de `ci.code_paths` distintos de `debfactory.version` que cambiaron |
| `label` | bool | la PR tiene `rebuild-all` |
| `all` | bool | resultado: reconstruir y comparar todo lo publicado |
| `reason` | string | `build-paths`, `config`, `label`, `diff-unavailable` o `none` |

`all = label || len(config) > 0 || len(paths) > 0 || reason == diff-unavailable`.

`reason` es la causa de mayor precedencia: `diff-unavailable` > `build-paths` > `config` > `label`
> `none`. El informe imprime una línea por cada causa presente (no solo la de `reason`), en ese
orden. En `main`, `label` es verdadero si alguna PR integrada en el rango tiene la etiqueta o si
no se pudieron leer sus etiquetas.
Cuando `all` es falso, `Plan.Compare` solo tiene las versiones cuyo manifiesto o lockfile cambió (como
hoy sin `code_paths`).

## 3. Conjunto de construcción (`build-paths.txt`, nuevo, en la herramienta)

Texto, una entrada por línea; `#` inicia comentario; una entrada que termina en `/` es prefijo, si no,
ruta exacta. MUST contenerse a sí mismo (`build-paths.txt`). La decisión usa siempre la lista de la
versión **nueva** (`to`), leída del repositorio de la herramienta con `git show <to>:build-paths.txt`
(el binario que decide puede no ser `to`, p. ej. en la PC); la copia embebida solo se usa si `to`
es el commit del propio binario. Si no se puede leer la lista de `to`, `reason = diff-unavailable`.
Un cambio en la lista cuenta como cambio de construcción.

## 4. Matriz (`Matrix`, `internal/ci/matrix.go`)

Campos nuevos en `MatrixEntry`: `published` y `suites`. Cambia el contenido:

- nivel 2 en ampliación: `L2Source` una entrada (con las suites que necesita), `L2Build` 2 por
  combinación nueva, `Test` 1 por combinación nueva;
- nivel 1 en ampliación: `Test` 1 por combinación nueva; las de una arquitectura ya publicada (suite
  nueva) llevan `Published: true` (nuevo campo booleano de `MatrixEntry`) para que el job baje el
  `.deb` publicado en lugar de un artefacto `l1-build`; una arquitectura nueva no tiene `.deb`
  publicado, así que lleva su `L1Build` y sus pruebas normales (decisión de la implementación).
- `L2Source` de una ampliación lleva `Suites` (campo nuevo, en el orden de la configuración): las
  suites que se compilan, nuevas o publicadas con una arquitectura nueva.

## 5. Artefacto de compilación de nivel 2 (`build.json`, `HostedBuild`)

Campo nuevo `lintian`: `{"result": "pass", "overrides": [...]}`; `accept` lo exige en las dos
variantes y vuelve a pasar lintian en la PC (D7).

## 6. Marca de fallo informado (`$RUNNER_TEMP/debfactory-reported`, nuevo)

Archivo que `ci main` escribe al notificar un fallo, con el nombre de la etapa informada (una línea
por fallo informado), y la línea `done` cuando `ci main` termina su propio informe (cualquier salida
después de informar sus errores). `ci notify --stage-file` no abre issue si la marca tiene `done` o
si la etapa actual del stage file (`$RUNNER_TEMP/debfactory-stage`) está en la marca; si la
ejecución murió en otra etapa sin terminar su informe (corte, timeout, pánico), abre o actualiza el
issue de respaldo con esa etapa. Vive solo durante el job.

`done` existe porque una ejecución que informa el fallo de un paquete y sigue hasta `sync` termina
con el stage file en `sync`: sin `done`, el respaldo abriría un issue falso (decisión de la
implementación).

## 7. Paquete sintético `tepache-tiny` (testdata)

| Elemento | Valor |
|----------|-------|
| Manifiesto | `testdata/fixtures/tiny/tepache-tiny.yaml`, junto a la fuente; los E2E lo copian a su proyecto (no está en `testdata/project`: sin lockfile versionado rompería las pruebas de `internal/ci` que usan ese proyecto) |
| Nivel | 1, `arch_map` amd64/arm64 |
| Release | `tepache-tiny_<v>_linux_<arch>.tar.gz` por arquitectura, más `SHA256SUMS` (el esquema admite un formato por manifiesto; el `zip` lo ejerce el canario bob) |
| Origen | `https://github.com/opentepache/tepache-tiny/releases/download/v<v>/…`, servido en local |
| Binario | Go estático (`CGO_ENABLED=0 -trimpath`), imprime `tepache-tiny <v>` |
| Lockfile | generado por el E2E con `lock` (no versionado) |

## 8. Procedencia de una versión ampliada (`provenance.json`, `internal/ci/provenance.go`)

Campo nuevo opcional `run` en cada `ProvAttestation` y en cada `ProvTest` (mismo tipo que
`Provenance.Run`): el run de GitHub que produjo y atestó ese `.deb` o ese informe de prueba. Si
falta, vale el `run` de nivel superior (compatibilidad con la procedencia de la 009). La página de
procedencia del sitio muestra el run de cada atestación y de cada prueba.

En una ampliación, la procedencia se **fusiona** en lugar de regenerarse:

- las atestaciones, pruebas, `.buildinfo` y `supply` de las combinaciones ya publicadas se copian de
  la procedencia anterior (`<data>/provenance/<pkg>/<versión>.json`), con su `run` explícito;
- las combinaciones nuevas se agregan con el run de la ampliación;
- `run`, `run_url` y `manifest_commit` de nivel superior conservan los de la publicación original;
- `audit_seq` conserva la entrada `publish` original; el campo nuevo opcional `extend_seqs` lista
  las entradas `extend` de cada ampliación, y el sha256 del archivo nuevo queda en la entrada
  `extend` (como hoy);
- `verified_by_pc` refleja la verificación de la ampliación (todas sus comprobaciones pasaron).

`debfactory verify` comprueba cada `.deb` contra el `run` de su atestación. Los `build.json` y
`test.json` que `restorePublished` repone en `dist/` para las combinaciones publicadas se derivan de
esta procedencia anterior y del estado, con el campo `restored: true`; no se inventa ningún
resultado.

**`test.json` de nivel 1 en una ampliación por suite**: en nivel 1 hay un `test.json` por
arquitectura que MUST cubrir todas las suites (`repo.Inputs`). La PC lo arma uniendo:

- los resultados de las suites ya publicadas, tomados de la procedencia anterior (`restored: true`
  en cada resultado repuesto);
- los resultados de las suites nuevas, del informe atestado de GitHub (`debfactory test --published`),
  tras verificar su atestación;

con `deb_sha256` igual al sha256 del estado en ambos casos; si el informe de GitHub trae otro
`deb_sha256` o una suite repetida, la ampliación falla. En nivel 2 no hace falta unir: hay un
`test.json` por suite y arquitectura.
