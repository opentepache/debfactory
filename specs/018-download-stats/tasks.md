# Tasks: Estadísticas de descargas por paquete

**Input**: los documentos de `specs/018-download-stats/`: plan, research D1–D8, data-model,
contracts/cli.md, contracts/public.md y quickstart.

**Tests**: sí. El proyecto exige pruebas sin servicios reales (`httptest`, reloj inyectado), y el
quickstart define los escenarios. Dentro de cada historia, las pruebas se escriben antes que el
código.

**Repositorios**: las rutas sin prefijo son de debfactory (`~/Develop/debfactory`). `site/` es
opentepache/site (`~/Develop/site`).

**Organization**: por historia de la spec.
- Fase 2: configuración, fuente de Cloudflare, atribución y formato del historial.
- US1: la recogida diaria, de punta a punta (primera entrega).
- US2: el informe privado (primera entrega).
- US3: los totales públicos en el sitio (segunda entrega, con condición de entrada).

**[Mantenedor]** marca lo que necesita una credencial, `sudo` o la PC de publicación.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Crear `internal/stats/stats.go` con el comentario `// Package stats …` (qué hace y
  specs/018-download-stats) y los tipos compartidos: `Row{Package, Version, Arch string; Apt, Other
  int}`, `Day` y `Meta` con los campos JSON de data-model.md § 2, y la interfaz `Source`:
  `Limits(ctx) (Limits, error)` y `Paths(ctx, from, to time.Time, onlyAPT bool) (Counts, error)`.
  `Limits{Retention, MaxDuration time.Duration; MaxRows int; CanFilter bool}`;
  `Counts{ByPath map[string]int; Estimated, Truncated bool}`.

---

## Phase 2: Foundational

**Purpose**: lo que bloquea a todas las historias.

- [X] T002 [P] Configuración en `internal/stats/config.go`: `LoadConfig(path)` lee el YAML de
  data-model.md § 1 y rechaza claves desconocidas. Reglas: «`zone` con 32 hexadecimales; `host` sin
  esquema ni ruta; `clients` con al menos un patrón que no empiece por `%`»; `provider` solo
  `cloudflare`; `schema` 1. Sin archivo devuelve `ErrNotConfigured`. `clients` ausente toma los dos
  patrones por defecto. Pruebas en `internal/stats/config_test.go`: válida, defectos, cada regla,
  clave desconocida y archivo ausente.
- [X] T003 [P] Atribución en `internal/stats/attribute.go`: `LoadIndex(auditPath)` lee
  `<data>/ci/audit.jsonl` y arma sha256 → paquete, versión y arquitectura con `debs` (nivel 1) y
  `builds.<suite>.{version,debs}` (nivel 2), en las entradas `publish` y `extend`; las demás se
  ignoran y las purgadas o retiradas se conservan. No importa `internal/ci` (evita un ciclo): lee
  solo los campos que usa. `Lookup(path)` acepta únicamente
  `/pool/<componente>/<letra>/<paquete>/<64 hex>.deb`, y «el nombre de la ruta MUST coincidir con el
  de la auditoría; si no, es "desconocida"». Pruebas en `internal/stats/attribute_test.go`: niveles
  1 y 2, extend, retirado, sha desconocido, nombre distinto, rutas con `..` o de otra forma, línea
  dañada (error con su número).
- [X] T004 [P] Historial en `internal/stats/store.go`: `Store{Dir}` sobre `<data>/stats` con
  `Days()`, `Read(day)`, `Write(Day)` y `Meta`/`SetMeta`. `Write` usa temporal, fsync y `rename`, y
  se niega a reemplazar un día existente («Ambos son finales: no se vuelven a pedir ni a escribir»).
  `downloads`: «una fila por paquete, versión y arquitectura; ordenada; sin filas en cero». Un
  archivo ilegible o de otro `schema` es un error que nombra el archivo. Bloqueo con `flock` en
  `<data>/stats/lock`: dos recogidas a la vez no se pisan. Pruebas en `internal/stats/store_test.go`.
- [X] T005 Fuente de Cloudflare en `internal/stats/cloudflare.go` (research D1–D3): POST a
  `https://api.cloudflare.com/client/v4/graphql` con `User-Agent: debfactory` y variables GraphQL,
  sin interpolar valores en la consulta. `Limits` lee `settings { httpRequestsAdaptiveGroups {
  enabled availableFields maxPageSize maxDuration notOlderThan } }`; `CanFilter` es que
  `availableFields` incluya el programa. `Paths` filtra por host, GET, estado 200 y
  `clientRequestPath_like: "/pool/%.deb"`, más el `OR` de `userAgent_like` si `onlyAPT`; pide solo
  `count`, `avg { sampleInterval }` y `dimensions { clientRequestPath }`. Con `maxPageSize` filas,
  `Truncated`. El token solo se envía a `https://api.cloudflare.com` (o a `127.0.0.1` en pruebas).
  4 intentos ante red, 408, 429 y 5xx; un 200 con `errors` falla sin repetirse; todo error pasa por
  `redact.String` con el token. Depende de T001 y T002.
- [X] T006 Pruebas de T005 en `internal/stats/cloudflare_test.go` con `httptest`: límites con y sin
  `userAgent`; conjunto no disponible; filas, muestreo y truncado; reintento de 502; `errors` sin
  reintento; token ausente de los errores; y que ninguna consulta pida como columna programa, IP,
  país ni hora (FR-011).
- [X] T007 Órdenes en `cmd/debfactory/stats.go`, conectadas en `cmd/debfactory/main.go` (uso,
  opciones `--config`, `--data`, `--token-file`, `--days`, `--package`, `--json`) según
  contracts/cli.md, con sus códigos de salida 0, 1 y 2. En esta tarea funciona `stats check`: muestra
  retención, duración máxima y `separar APT: sí|no`. El token se lee de
  `$CREDENTIALS_DIRECTORY/token` o `--token-file`, y se rechaza un archivo legible por otros.
  Pruebas en `cmd/debfactory/main_test.go`. Depende de T005.
- [X] T008 [Mantenedor] Crear el token «Zone Analytics: Read» de la zona `opentepache.org` y correr
  `stats check` (quickstart § 1). Anotar en `specs/018-download-stats/research.md` (D2, D3) los
  límites reales y si se puede separar APT. **Decide la entrada de la fase 5.** Hecho el 2026-12-28 con una consulta
  suelta, antes de que existiera `stats check`: sí se puede separar.

**Checkpoint**: `stats check` responde con los límites reales de la zona.

---

## Phase 3: User Story 1 - Recoger los totales de cada día (Priority: P1) 🎯 MVP

**Goal**: cada día terminado queda guardado una sola vez, sin intervención.

**Independent Test**: con un hosting simulado se recogen varios días, se repite y se simula una
pausa; los totales coinciden con los servidos y no cambian al repetir.

### Pruebas

- [X] T009 [US1] `internal/stats/collect_test.go`, con `Source` falsa y reloj fijo, los 6 escenarios
  de la historia 1: 12 descargas de un `.deb`; repetir no cambia ningún archivo (10 veces, SC-002);
  5 días de pausa; pausa mayor que la retención (`no_data`, no cero); fallo a mitad (ese día queda
  pendiente y se sigue con los demás); el día en curso, y el terminado hace menos de 6 horas, no se
  guardan. Además: respuesta truncada que se parte, rutas desconocidas, sin filtro
  (`filtered: false`, `apt` 0) y muestreo con `apt` mayor que el total (`other` 0).

### Implementación

- [X] T010 [US1] `Collect` en `internal/stats/collect.go`: fija `start` en la primera corrida («el
  día más antiguo que el hosting conservaba en la primera recogida»), calcula los pendientes «desde
  `start` hasta el último día terminado hace 6 horas o más, sin archivo», los recoge del más antiguo
  al más nuevo, parte en dos los intervalos truncados o mayores que `MaxDuration`, atribuye con T003
  y escribe con T004. Un día fuera de la retención se guarda `no_data`. Devuelve recogidos, sin
  datos, pendientes y errores.
- [X] T011 [P] [US1] Copia en `internal/stats/backup.go`: `rclone copy` de `days/` y `meta.json` a
  `backup`, sin borrar nada en el destino. Rechaza un `backup` igual o interior a un destino público
  (`repo.destinations` no está en la PC: se compara con el `remote` de
  `/srv/debfactory/site/config.yaml` si existe). Sin `backup`, aviso en cada corrida (FR-023).
  Pruebas en `internal/stats/backup_test.go` con un `rclone` falso en el PATH.
- [X] T012 [US1] `stats collect` en `cmd/debfactory/stats.go`, con la salida y los códigos de
  contracts/cli.md; sin configuración termina con 0 y `stats: sin configurar`. Depende de T010 y T011.
- [X] T013 [P] [US1] Unidades `ci/host/debfactory-stats.service` (`Type=oneshot`, `User=dfpub`,
  `LoadCredential=token:/etc/credstore/debfactory-stats`, `ConditionPathExists` del config,
  `ReadWritePaths=/srv/debfactory/data/stats` y el endurecimiento de `opentepache-site.service`) y
  `ci/host/debfactory-stats.timer` (diario a las 07:00 UTC, `Persistent=true`,
  `RandomizedDelaySec=15m`). `ci/host/setup.sh` las instala, crea `/srv/debfactory/stats` y
  `<data>/stats` (dueño `dfpub`) y no activa el temporizador: dice cómo hacerlo.
- [X] T014 [P] [US1] `just tool-install` mueve el enlace `/srv/debfactory/tools/current` a la versión
  instalada, también cuando ya estaba instalada, con `ln -sfn` y `mv -T` como `site-install`
  (`justfile`). El lanzador `ci/runner/launcher.sh` sigue exigiendo la versión fijada; su prueba
  cubre que `current` no se acepta como versión.
- [X] T015 [US1] Aviso de atraso: etapa `Stats` en `internal/report/errors.go`, `Pending(dir, now)`
  en `internal/stats/collect.go` y `checkStats` en `internal/ci/notify.go`, llamada junto a
  `checkExpiry` en `internal/ci/run.go` y añadida a `selfClosingStages`. Abre el issue «si el día
  pendiente más antiguo tiene más de 3 días», con fecha y número de días y sin cifras de descargas;
  lo cierra al ponerse al día. Sin `<data>/stats` no hace nada; un error solo se escribe en el log.
  Pruebas en `internal/ci/notify_test.go`, incluida una publicación con `<data>/stats` dañado que
  termina bien (FR-007, SC-008).
- [X] T016 [P] [US1] `internal/ci/doctor.go`: último día recogido, días pendientes, copia configurada
  y temporizador activo; todo como aviso, nunca como fallo. Pruebas en `internal/ci/doctor_test.go`.

**Checkpoint**: la recogida corre sola y avisa si se atrasa. Conviene activarla ya: lo que el hosting
borre no vuelve.

---

## Phase 4: User Story 2 - Informe privado (Priority: P1)

**Goal**: con una orden, el mantenedor ve qué se baja, qué no y cómo cambia.

**Independent Test**: con un historial de ejemplo, el informe da los totales, el orden y la lista de
paquetes sin descargas esperados. No necesita US1 en marcha: usa archivos de `days/`.

- [X] T017 [US2] `internal/stats/report_test.go` con un historial de ejemplo en
  `internal/stats/testdata/`: los 5 escenarios de la historia 2, un pico, días `no_data`, estimados
  y sin filtrar, y la salida JSON.
- [X] T018 [US2] `Report` en `internal/stats/report.go`: total y paquetes por descargas APT; lista
  aparte de publicados sin descargas (los vigentes según `<data>/ci/state.yaml`); «otros» y
  desconocidas; picos («si un paquete supera 10 veces su mediana diaria del periodo y 100
  descargas»). La comparación «solo existe si el periodo anterior tiene todos sus días recogidos
  desde `start`»; si no, lo dice.
- [X] T019 [US2] Detalle con `--package` en `internal/stats/report.go`: totales por versión y
  arquitectura, y versiones publicadas en el periodo según la auditoría. Un paquete que nunca se
  publicó es un error de uso.
- [X] T020 [US2] `stats report` en texto y con `--json` en `cmd/debfactory/stats.go`, sin red ni
  token, y receta `just stats *args` en `justfile` (`sudo -u dfpub` con `tools/current`).

**Checkpoint**: primera entrega completa.

---

## Phase 5: User Story 3 - Totales públicos en el sitio (Priority: P2, segunda entrega)

**Condición de entrada**: T008 confirma que se puede separar APT (FR-009) y hay al menos 14 días
recogidos cuyo informe el mantenedor da por creíble.

**Goal**: el sitio muestra el total del repositorio y el de cada paquete con 100 descargas o más.

**Independent Test**: con un historial de ejemplo, los totales del sitio coinciden con los del
informe y no aparece ningún otro dato.

- [ ] T021 [US3] `Public` en `internal/stats/public.go` y su llamada al final de `stats collect`:
  escribe `<data>/stats/public.json` de forma atómica con exactamente los campos de
  contracts/public.md. `packages` solo con 100 o más; el total incluye retirados, purgados y los que
  no llegan a 100; sin ningún día filtrado no se escribe. Pruebas en
  `internal/stats/public_test.go`: 99 y 100, retirado, `no_data`, sin filtrar, claves exactas del
  JSON y que añadir días nunca baja un total (FR-020).
- [ ] T022 [P] [US3] Leer el archivo en `site/internal/model/downloads.go`: ausente, ilegible o de
  otro `schema` da «sin totales» y una línea en el log, nunca un fallo. Pruebas en
  `site/internal/model/downloads_test.go`.
- [ ] T023 [US3] Mostrar los totales en `site/internal/render/templates/` y los textos en
  `site/internal/render/i18n/` (inglés y español): portada y página de paquete, con «desde <fecha>»,
  la palabra «descargas» y un enlace a la explicación de qué se cuenta, qué no y que no se guardan
  datos de las personas (FR-018, FR-022). Un paquete que falta no muestra nada. Pruebas en
  `site/internal/render/downloads_test.go`; los límites de peso y accesibilidad siguen en
  `quality_test.go`. Depende de T022.
- [ ] T024 [US3] En `site/cmd/opentepache-site/main.go` y `site/internal/upload/upload.go`: un cambio
  de `public.json` cuenta como cambio del sitio con el mismo serial, y el archivo no se sube. Prueba
  de los dos casos.

**Checkpoint**: segunda entrega completa.

---

## Phase 6: Polish

- [X] T025 [P] Sección «Estadísticas de descargas» en `docs/operacion-ci.md`: crear el token y
  guardarlo, bucket privado y su permiso en rclone, `config.yaml`, activar el temporizador,
  `just stats`, restaurar de la copia, apagarlo, y qué mide y qué no.
- [X] T026 [P] Actualizar `CLAUDE.md` (mapa del código: `stats`; órdenes de la CLI) y la nota de
  fuera de alcance de `specs/006-repo-website/spec.md`, que remite a esta fase.
- [X] T027 Correr `just check` en partes paralelas y la revisión de privacidad del quickstart § 4.
- [ ] T028 [Mantenedor] Primera entrega en la PC: integrar, `just tool-install`,
  `sudo ci/host/setup.sh`, y quickstart §§ 3 y 5, según `specs/018-download-stats/quickstart.md`.
- [ ] T029 PR en opentepache/packages con `debfactory.version` nuevo, para que `main` y `refresh`
  avisen de los atrasos (T015).

---

## Dependencies & Execution Order

- **Fase 1 → Fase 2 → US1**. T008 necesita T007 y el token; no bloquea escribir US1 ni US2.
- **US2** solo depende de la fase 2 (T003, T004): puede hacerse en paralelo con US1.
- **US3** depende de US1 y de su condición de entrada.
- **T025–T029** cierran la primera entrega, antes de US3. US3 repite T027 y sus despliegues.

```text
T001 → T002, T003, T004 → T005 → T006, T007 → T008 (token)
                        ├→ US1: T009 → T010 → T012 → T015; T011, T013, T014, T016 aparte
                        └→ US2: T017 → T018 → T019 → T020
US1 + T008 + 14 días → US3: T021; T022 → T023 → T024
```

## Parallel Example

```text
Fase 2:  T002 (config.go) · T003 (attribute.go) · T004 (store.go)
US1:     T011 (backup.go) · T013 (ci/host) · T014 (justfile) · T016 (doctor.go)
US2 entera, en paralelo con US1 después de la fase 2
```

## Implementation Strategy

1. **MVP = fases 1, 2 y US1.** Se activa cuanto antes, aunque falte el informe: cada día sin recoger
   más allá de la retención se pierde.
2. **US2** completa la primera entrega. Un solo PR en debfactory para fases 1–4 y 6.
3. **Pausa de al menos 14 días** para comprobar que los números son creíbles.
4. **US3**, con un PR en debfactory (T021) y otro en site (T022–T024).
