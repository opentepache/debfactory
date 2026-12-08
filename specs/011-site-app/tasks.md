---
description: "Tareas de la fase 011: sitio web como aplicación propia"
---

# Tasks: Sitio web como aplicación propia

**Input**: specs/011-site-app/ (plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md)

**Tests**: se incluyen. La constitución (VII) y CLAUDE.md piden pruebas sin servicios reales
(`httptest`, rclone local o falso). La spec exige una prueba de paridad (SC-004).

**Rutas**:
- Las que empiezan con `site/` son del repositorio nuevo `opentepache/site`, clonado junto a
  debfactory (`../site`).
- Las demás son de debfactory.
- `packages/` es el repositorio `opentepache/packages`.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: se puede hacer en paralelo: otro archivo y sin depender de tareas pendientes.
- **[Story]**: historia de usuario de spec.md (US1–US4).

---

## Phase 1: Setup (repositorio nuevo)

**Purpose**: dejar listo `opentepache/site` con la misma forma que debfactory.

- [ ] T001 Crear el repositorio público `opentepache/site`: lo hace el mantenedor, porque publica
  algo. Configurarlo con protección de `main`, borrado automático de ramas y sin GitHub Pages, y
  clonarlo en `../site`.
- [ ] T002 Inicializar `site/go.mod` (módulo `opentepache-site`, `go 1.26.4`, `GOTOOLCHAIN=local`)
  con la única dependencia `go.yaml.in/yaml/v3` (la misma versión de `go.mod` de debfactory), más
  `site/LICENSE` (MIT, igual que debfactory) y `site/.gitignore`.
- [ ] T003 [P] Crear `site/justfile` con las recetas:
  - `check`: gofmt, `go vet` y `go test ./...`;
  - `bin`: compila `bin/opentepache-site` con `-trimpath` y la versión por `-ldflags`;
  - `site` y `site-serve`: vista previa desde `testdata/site/site.json`, como hoy `just site` de
    debfactory.
- [ ] T004 [P] Crear `site/.github/workflows/check.yml`: `just check` en PR y en `main`, con
  permisos `contents: read` y acciones fijadas por sha, como `ci/workflows/tool.yml`.
- [ ] T005 [P] Crear `site/CLAUDE.md` y `site/README.md`: qué es la aplicación, su contrato
  (enlace a `specs/011-site-app/contracts/` de debfactory) y las convenciones (español, RFC 2119
  en inglés, commits `área: qué cambia (#PR)` sin pies generados).

---

## Phase 2: Foundational (contrato y código mudado)

**Purpose**: el contrato `site.json` de los dos lados y el render ya funcionando en el
repositorio nuevo. Bloquea todas las historias.

- [ ] T006 Agregar `Export(m *Model, dataDir string) error` en `internal/site/model.go`.
  - Escribe `<data>/site/site.json` con un temporal en el mismo directorio y `rename` atómico
    (data-model §1).
  - Lo llama quien ya tiene `<data>/lock` tomado.
- [ ] T007 Agregar en debfactory la prueba de contrato en `internal/site/export_test.go`.
  - Exporta el modelo de `testdata/project` y lo compara con el nuevo fixture
    `testdata/site/site.json`.
  - Con `-update`, regenera el fixture.
  - Comprueba la escritura atómica: si el `rename` falla, no queda ningún `site.json` a medias.
- [ ] T008 [P] Crear `site/internal/model/model.go` con los tipos de `site.json` `schema: 1`
  (contracts/site-data.md), copiados de `internal/site/model.go` de debfactory.
  - Lectura estricta.
  - Un `schema` distinto de 1 da el error tipado `ErrSchema`, con el mensaje
    `site.json: schema N no soportado (esta versión entiende: 1)`.
  - Los campos desconocidos se ignoran: son cambio compatible.
- [ ] T009 [P] Crear `site/internal/model/model_test.go` con la copia del fixture en
  `site/testdata/site/site.json`. Casos: lectura correcta, schema 99 y campo extra ignorado.
- [ ] T010 Mudar el render a `site/internal/render/`.
  - Desde `internal/site/`: `render.go`, `seo.go`, `i18n.go`, `embed.go`, `templates/`,
    `assets/` e `i18n/`.
  - Se adaptan solo los imports al tipo `model.Model`.
  - Se mantienen `MaxPageBytes = 100*1024`, `checkPath` y `reservedDirs` (`dists/`, `pool/`).
  - `reservedFiles` se reemplaza por un conjunto de rutas que recibe el render: las de `files` de
    `gen-N.json` (T020). En `preview`, sin `<data>`, queda `debfactory.gpg` como valor por
    defecto.
- [ ] T011 Mudar a `site/internal/render/` las pruebas del render, ajustadas para cargar el
  modelo desde `testdata/site/site.json` en vez de construirlo desde `testdata/project`:
  `render_test.go`, `quality_test.go`, `provenance_test.go`, `level2_test.go` y
  `preview_test.go`.
- [ ] T012 Agregar la meta `generator` (`opentepache-site X.Y.Z`) y la versión en el pie, en
  `site/internal/render/templates/base.html` (FR-018). La versión entra por
  `site/internal/version/version.go`, fijada con `-ldflags` y con `dev` por defecto.
- [ ] T013 Verificar los nombres reservados en `site/internal/model/model.go`: ningún
  `packages[].name` puede coincidir con una ruta de primer nivel del sitio. Es la copia de
  `manifest.ReservedNames` (contracts/site-data.md), con una prueba que falla si un paquete se
  llama `assets`.

**Checkpoint**: `go test ./...` pasa en el repositorio nuevo y `preview` genera el sitio desde el
fixture.

---

## Phase 3: User Story 1 - Regenerar y subir el sitio a mano, sin CI (Priority: P1) 🎯 MVP

**Goal**: con el CI detenido, una orden en la PC regenera y sube el sitio de la generación vigente
(SC-002).

**Independent Test**: quickstart, escenarios 3, 4, 5 y 6.

### Tests for User Story 1

- [ ] T014 [P] [US1] Pruebas de `site/internal/lock/lock_test.go`.
  - Con `<data>/lock` tomado por otro proceso (flock), `Acquire` devuelve `ErrBusy` sin esperar.
  - Libre, lo toma y lo suelta.
- [ ] T015 [P] [US1] Pruebas de la generación vigente en `site/internal/model/generation_test.go`
  (data-model §2).
  - Sin `<data>/public/current`: "nada publicado".
  - `current` apunta a `gen-N` y `gen-N.json` dice el serial N: coincide con `site.json.serial`,
    o da `ErrStale` nombrando los dos seriales.
  - El conjunto `files` se devuelve completo, por ejemplo con `debfactory.gpg` y un archivo nuevo
    de la raíz.
- [ ] T016 [P] [US1] Mudar a `site/internal/upload/upload_test.go` las pruebas de
  `internal/sync/site_test.go`, con un remoto rclone local (`:local:`). Se agregan estos casos:
  - una ruta del repositorio (`dists/trixie/InRelease`, o un archivo de la raíz que solo está en
    `files` de `gen-N.json`) en `previous_files` o `pending` del registro: error, y nada subido
    ni borrado (data-model §5, FR-016a);
  - un árbol que trae una ruta de `files` de `gen-N.json`: error sin subir nada;
  - `robots.txt`, `favicon.ico`, `apple-touch-icon.png` y las rutas de `keep` fuera del árbol pero
    en `previous_files`: no se borran y se avisa en el log (FR-016c);
  - un árbol que trae una ruta de `keep` (`BingSiteAuth.xml`): error sin subir nada;
  - el registro viejo sin `app_version` ni `data_schema` se lee y se continúa;
  - `--dry-run` no escribe en el destino ni en el registro.
- [ ] T017 [P] [US1] Prueba de la configuración en `site/internal/config/config_test.go`
  (data-model §4).
  - Rechaza claves desconocidas, y un `default` que no esté en `destinations`.
  - Lee `keep` y `cache_control` (`immutable` y `mutable`). Los destinos solo tienen `remote` y
    `public_url`.
- [ ] T018 [P] [US1] Pruebas de la CLI en `site/cmd/opentepache-site/main_test.go`: códigos de
  salida 0, 1, 2, 3, 4 y 5, y las tres formas de la última línea de stdout (contracts/cli.md).

### Implementation for User Story 1

- [ ] T019 [P] [US1] Implementar `site/internal/lock/lock.go`: flock no bloqueante de
  `<data>/lock`, el mismo archivo y la misma semántica que `repo.Acquire` de debfactory
  (research D4).
- [ ] T020 [P] [US1] Implementar `site/internal/model/generation.go`, que lee de
  `<data>/public/current` → `gen-N.json` el `serial` y el conjunto `files` de rutas del
  repositorio (data-model §2).
- [ ] T021 [P] [US1] Implementar `site/internal/config/config.go` (data-model §4).
  - Claves: `data`, `destinations.<nombre>` (`remote`, `public_url`), `default`, `keep` y
    `cache_control.immutable` / `cache_control.mutable`.
  - Valor por defecto de la ruta: `/srv/debfactory/site/config.yaml`.
- [ ] T022 [US1] Mudar la subida a `site/internal/upload/`.
  - Origen: `SyncSite`, `SiteDeletions` y `SiteRecord` de `internal/sync/site.go`, y la parte
    necesaria de `internal/sync/rclone.go` (`copy --files-from` y `delete --files-from`, nunca
    `sync`).
  - Agregar los campos opcionales `app_version` y `data_schema` al registro
    `<data>/sync/<dest>.site.json`.
  - Agregar la protección de las rutas del repositorio (`dists/`, `pool/` y todas las de `files`
    de `gen-N.json`) y de los archivos protegidos (research D7, FR-016a, FR-016c).
- [ ] T023 [US1] Implementar `publish` en `site/cmd/opentepache-site/main.go` (contracts/cli.md),
  con `--data`, `--dest`, `--dry-run` y `--config`.
  - Pasos: lock → leer `site.json` → serial → render en `<data>/site/<digest>/` → subida por
    fases → registro.
  - Mapear los errores a los códigos 1–5.
  - El log de cada fase va a stderr; la última línea de stdout es el resumen, con la misma forma
    que hoy (`subidas S, borradas B`).
  - Tras una subida real, `HEAD` a cada ruta de `keep` en `public_url`. Una respuesta distinta de
    200 es un aviso en stderr, sin cambiar el código de salida (contracts/cli.md). Probarlo con
    `httptest` en T018.
- [ ] T024 [P] [US1] Implementar `preview --in --out`, `serve --dir --addr` (solo loopback, como
  `debfactory site serve`) y `version`, en `site/cmd/opentepache-site/main.go`.
- [ ] T025 [US1] Agregar `debfactory site export [--root] [--data] [--out FILE|-]` en
  `cmd/debfactory/site.go`.
  - Arma el modelo (`site.FromData`) y lo verifica.
  - Toma `<data>/lock` con `repo.Acquire`, salvo con `--out`, y llama `site.Export`.
  - Reemplaza `site data`, que queda como alias hasta el release B.
- [ ] T026 [US1] Pruebas de `site export` en `cmd/debfactory/main_test.go`: con `<data>/lock`
  tomado, falla con "otra operación está en curso"; `--out -` escribe en stdout sin tomar el
  bloqueo.

**Checkpoint**: el escenario 3 del quickstart funciona con un remoto local: `site export` y
después `opentepache-site publish`.

---

## Phase 4: User Story 2 - Cambiar el sitio sin release de debfactory ni PR en packages (Priority: P1)

**Goal**: un release del sitio se instala verificado y se publica sin tocar debfactory ni
`packages` (SC-001, FR-017).

**Independent Test**: quickstart, escenarios 1, 2 y 9.

- [ ] T027 [US2] Crear `site/.github/workflows/release.yml`, inspirado en `ci/workflows/tool.yml`.
  - Se dispara con un tag `vX.Y.Z`.
  - Compila `opentepache-site-linux-amd64` de forma reproducible (`-trimpath`, `-buildvcs=false`,
    versión por `-ldflags`, `CGO_ENABLED=0`).
  - Atesta con `actions/attest-build-provenance` y publica el release.
  - Permisos mínimos (`contents: write`, `id-token: write`, `attestations: write`) y acciones
    fijadas por sha.
- [ ] T028 [P] [US2] Escribir la prueba de paridad en `site/internal/render/parity_test.go`
  (SC-004).
  - Compila `debfactory site build` desde el commit de debfactory fijado en
    `site/testdata/parity/debfactory.version`, sobre `testdata/site/site.json`.
  - Compara los dos árboles byte a byte, salvo la meta `generator` y el pie.
  - Va detrás de la etiqueta de compilación `parity`; `just parity` la ejecuta.
- [ ] T029 [US2] Agregar la receta `site-install VERSION=""` al `justfile` de debfactory
  (contracts/cli.md).
  - Pasos: `gh release download` → `gh attestation verify --repo opentepache/site
    --signer-workflow opentepache/site/.github/workflows/release.yml` → `version` igual a la
    pedida → `sudo install` en `/srv/debfactory/site/releases/<v>/` → enlace temporal y `mv -T`
    sobre `current`.
  - Sin versión, toma el último release.
  - Si algo falla, `current` no cambia.
- [ ] T030 [US2] Sacar `v1.0.0` del sitio después de que pase la paridad (T028). Lo hace el
  mantenedor, porque publica.

**Checkpoint**: en la PC, `just site-install 1.0.0` y `opentepache-site publish --dry-run`
muestran que solo cambiarían las páginas por la meta `generator` y el pie.

---

## Phase 5: User Story 3 - El sitio se actualiza solo dentro del flujo de publicación (Priority: P2)

**Goal**: tras cada publicación, retiro o refresco, debfactory exporta y ejecuta la aplicación, y
maneja el issue `site` (FR-009, FR-010, SC-003).

**Independent Test**: quickstart, escenarios 7 y 8.

### Tests for User Story 3

- [ ] T031 [P] [US3] Pruebas de `internal/ci/site_test.go` con un binario falso, que es un script
  en `t.TempDir()` que imprime líneas y sale con el código pedido.
  - Salida 0: `StagePassed(site)`.
  - Salida 3 y después 0: se reintenta y la etapa pasa sin issue. Usar un reloj y una espera
    inyectables para que la prueba no espere de verdad.
  - Salida 3 durante más de 2 minutos, salidas 1, 2, 4 o 5, binario ausente o límite vencido:
    issue `site` con la última línea de stderr. La ejecución termina con error (como hoy, con
    `failErr`) y la publicación no se revierte (FR-010).
  - `ci site` (la acción manual del workflow) sigue el mismo camino que `ci main` (FR-011).
  - El entorno del hijo solo tiene `PATH`, `HOME`, `LANG` y `TZ`: el falso vuelca `env` y la
    prueba busca `GITHUB_TOKEN` y `GNUPGHOME`.
  - Con `site.app` vacío, se usa el generador interno.
- [ ] T032 [P] [US3] Pruebas de la configuración en `internal/config/config_test.go`: `site.app`
  opcional, y si se da, debe ser una ruta absoluta.

### Implementation for User Story 3

- [ ] T033 [US3] Agregar `App string \`yaml:"app"\`` a `config.Site` en
  `internal/config/config.go`, validado como ruta absoluta.
- [ ] T034 [US3] Reescribir `siteUpload` en `internal/ci/site.go` (contracts/cli.md, etapa
  `site`).
  - Arma, verifica y exporta el modelo con `<data>/lock` tomado, y lo suelta.
  - Si `Cfg.Site.App` está vacío, sigue el camino actual (`BuildDigest` y `SyncSite`).
  - Si no, ejecuta `<app> publish --data <data>` con el entorno mínimo y un límite de 15 minutos,
    copia stdout y stderr al log, y convierte una salida distinta de 0 en un `report.Site` con la
    última línea de stderr.
  - Con el código 3, reintenta cada 10 segundos durante 2 minutos como máximo (research D4).
- [ ] T035 [US3] Ampliar `SiteChecks` en `internal/ci/doctor.go` (contracts/hosting.md). No lee
  la configuración de la aplicación.
  - `favicon.ico`, `apple-touch-icon.png` y `robots.txt` responden 200.
  - Aviso si la meta `generator` de la portada no coincide con `app_version` del registro.
  - El último disparo de `opentepache-site.service` terminó en `success`, leído con
    `systemctl show -p Result -p ExecMainStatus` a través de la interfaz `Host` que ya usa
    `HostChecks`. Aviso si nunca corrió (FR-010, research D10).
  - Probarlo con `httptest` y un `Host` falso en `internal/ci/doctor_test.go`.
- [ ] T036 [US3] E2E en `internal/repotest/site_test.go`, con un binario falso de la aplicación,
  sin depender de `../site` ni de la red (CLAUDE.md).
  - El falso es un programa Go de `internal/repotest/fakesite/`, compilado en la prueba. Lee
    `<data>/site/site.json`, comprueba su `schema` y su `serial` contra `gen-N.json`, y escribe
    la línea de resumen.
  - Publica con `site.app` apuntando al falso, y comprueba que el `site.json` exportado tiene el
    paquete nuevo y que la línea de resumen llega al log.
  - La prueba real de la aplicación contra un `site.json` exportado vive en el repositorio del
    sitio (T009 y T011).
- [ ] T037 [US3] Release A de debfactory: PR, integración y bump de `debfactory.version` en
  `packages` con commit firmado. Sin `site.app` en `packages` no cambia el comportamiento
  (research D8, paso 2).
- [ ] T038 [US3] PR en `packages` que pone `site.app: /srv/debfactory/site/current/opentepache-site`
  en `packages/config/debfactory.yaml`, con commit firmado, después de T030 en la PC. Validarlo
  con el escenario 8 del quickstart.

**Checkpoint**: una publicación real sube el sitio con la aplicación. El log termina con la línea
`(opentepache-site 1.0.0)`.

---

## Phase 6: User Story 4 - Regeneración periódica sin intervención (Priority: P3)

**Goal**: un temporizador repara un sitio atrasado sin CI (FR-007).

**Independent Test**: quickstart, escenario 10.

- [ ] T039 [P] [US4] Crear `ci/host/opentepache-site.service`.
  - `Type=oneshot`, `User=dfpub`.
  - `ExecStart=/srv/debfactory/site/current/opentepache-site publish`.
  - `SuccessExitStatus=3`, endurecimiento como `debfactory-refresh.service`, y
    `Environment=` solo con `LANG` y `TZ`.
- [ ] T040 [P] [US4] Crear `ci/host/opentepache-site.timer`: `OnCalendar=*-*-* 00/6:17:00`,
  `RandomizedDelaySec=10m` y `Persistent=true`.
- [ ] T041 [US4] Instalar y habilitar los dos archivos en `ci/host/setup.sh`, junto a
  `debfactory-refresh`, y crear `/srv/debfactory/site/{releases}` con dueño `root` y
  `config.yaml` de ejemplo `dfpub` 0600 (data-model §3, §4), si no existen.

**Checkpoint**: `systemctl start opentepache-site.service` termina bien, también con una
publicación en curso.

---

## Phase 7: Polish & release B

**Purpose**: quitar el sitio de debfactory (FR-003, SC-006) y documentar. Solo después de que
T038 lleve al menos una semana funcionando.

- [ ] T042 Quitar de debfactory:
  - `internal/site/{render,seo,i18n,embed}.go`, `templates/`, `assets/` e `i18n/`, con sus
    pruebas (`render_test.go`, `quality_test.go`, `provenance_test.go`, `level2_test.go` y
    `preview_test.go`);
  - `SyncSite`, `SiteDeletions` y `SiteRecord` de `internal/sync/site.go`, con su prueba.
  - Conservar `model.go`, `verify.go`, `commands.go` y `Export`.
- [ ] T043 Quitar `site build`, `site serve`, `site sync` y el alias `site data` de
  `cmd/debfactory/site.go` y de `main_test.go`, y las recetas `site` y `site-serve` del
  `justfile`.
- [ ] T044 En `internal/ci/site.go`, quitar el camino del generador interno. En
  `internal/config/config.go`, `site.app` pasa a ser obligatorio si `site.enabled`.
- [ ] T045 [P] Reescribir la § 7 (sitio web) de `docs/operacion-ci.md`: instalar o actualizar con
  `just site-install`, regenerar a mano, el temporizador, la lista `keep`, el issue `site` y cómo
  volver a un release anterior (mover `current`).
- [ ] T046 [P] Actualizar el mapa de `CLAUDE.md`: `site` ahora es "modelo y exportación del
  sitio; la generación vive en opentepache/site". Actualizar también el comentario
  `// Package site` de `internal/site/doc.go`.
- [ ] T047 Comprobar SC-006: `grep -r "html/template" internal/` sin resultados en el sitio, y
  `just check` y `just e2e` pasan.
- [ ] T048 Release B de debfactory y bump en `packages`.
- [ ] T049 Ejecutar el quickstart completo (escenarios 1–10) y anotar los resultados en el PR del
  release B, con los tiempos medidos de SC-001, SC-002 y SC-003.

---

## Dependencies & Execution Order

- **Setup (T001–T005)** → **Foundational (T006–T013)** → historias.
- **US1 (T014–T026)**: depende solo de Foundational. Es el MVP: con un remoto local ya prueba la
  regeneración manual.
- **US2 (T027–T030)**: depende de US1, porque el binario que se atesta es el de `publish`.
- **US3 (T031–T038)**:
  - T031–T036 dependen de T006 y T025 en debfactory.
  - T036 usa además el binario de US1.
  - T038 depende de T030 (el release instalado) y de T037.
- **US4 (T039–T041)**: depende de US1. Es independiente de US3.
- **Polish (T042–T049)**: depende de T038 en producción.

```text
T001 → T002 → {T003,T004,T005}
T006 → T007          T008 → T009 → T010 → T011 → {T012,T013}
US1: {T014..T018} → {T019,T020,T021} → T022 → T023 → T024 ; T025 → T026
US2: T027, T028 → T030 ; T029
US3: {T031,T032} → T033 → T034 → {T035,T036} → T037 → T038
US4: {T039,T040} → T041
Polish: T042 → T043 → T044 → {T045,T046} → T047 → T048 → T049
```

## Parallel Examples

- **Foundational**: T006 y T007, en debfactory, en paralelo con T008 y T009, en el sitio.
- **US1**: las cinco pruebas T014–T018 juntas. Después T019, T020 y T021 juntas, y T025 y T026
  (debfactory) en paralelo con T022–T024 (sitio).
- **US2**: T027 (workflow), T028 (paridad) y T029 (receta) son archivos distintos.
- **US4**: T039 y T040.

## Implementation Strategy

1. **MVP (US1)**:
   - Setup, Foundational y US1: el mantenedor ya puede regenerar a mano.
   - Detener y validar con el escenario 3 del quickstart, contra un remoto local y después con
     `--dry-run` contra `r2`.
2. **US2**: release atestado e instalación verificada; desde aquí el sitio cambia sin debfactory.
3. **US3**: release A y PR en `packages`. El flujo usa la aplicación.
4. **US4**: temporizador.
5. **Release B**: quitar el generador interno.

Cada paso deja el sitio en línea. Hasta T038, el generador interno sigue siendo el que publica
desde el flujo.
