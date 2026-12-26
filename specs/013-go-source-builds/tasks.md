# Tasks: Nivel 2 para programas en Go

**Input**: documentos de `specs/013-go-source-builds/`: plan, research D1–D11, data-model,
contracts/level2-go.md y quickstart.

**Tests**: sí. El proyecto exige pruebas sin servicios reales (fixtures, resolvedor falso) y el
quickstart define pruebas unitarias, de integración y e2e.

**Organization**: por historia de la spec. La fase 2 generaliza lo que hoy da Zig por hecho y no
cambia el comportamiento de ghostty. US1 agrega Go. US2 cubre sus licencias. US3 cubre la
recompilación por terceros. US4 cubre las versiones nuevas.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Leer, para ubicar cada suposición de Zig (mapa en research D5/D6):
  - `internal/build/lock2.go`, `level2.go`, `hosted.go`, `depslicense.go`, `lockcmd.go`, `env.go`
  - `internal/supply/zigdeps.go`, `toolchain.go`, `report.go`
  - `internal/lock/lock.go`
  - `internal/manifest/types.go` y `semantic.go` (`phase009`, `licenseExceptions`)
  - `internal/srcpkg/srcpkg.go`, `internal/srcbuild/srcbuild.go`
  - `internal/repo/inputs.go`, `internal/ci/accept.go`
  - `testdata/project/docs/recompilar-nivel2.md`
- [X] T002 [P] Crear los fixtures de `testdata/gomod/`:
  - un `go.mod` con línea `go 1.27.0`;
  - un `go.sum` con dos módulos, sus líneas `/go.mod` y una ruta con mayúsculas;
  - un `vendor/modules.txt` con dos módulos, un reemplazo local `=> ./local`, un reemplazo hacia
    otro módulo `# example.com/old v1.0.0 => example.com/new v1.1.0` y una línea
    `## explicit; go 1.22`;
  - tres zips de módulo mínimos (`example.com/a@v1.0.0`, `example.com/Upper@v0.1.0`,
    `example.com/new@v1.1.0`) con LICENSE y un `.go`, cada uno con su línea en `go.sum`.

  El `h1:` de cada zip se calcula una vez con el Go del host (`go mod download -json` contra un
  `GOPROXY=file://` local) y queda escrito en el `go.sum` del fixture. En
  `testdata/gomod/README.md` va cómo regenerarlos.

---

## Phase 2: Foundational (generalizar sin cambiar Zig)

**Purpose**: el formato de Go, el lockfile, el esquema y la interfaz de gestores. Bloquea todas
las historias. Al terminar, ghostty y `level2-zig` MUST dar el mismo resultado que antes.

### `internal/gomod` (nuevo, puro)

- [X] T003 [P] Escribir `internal/gomod/gomod_test.go` con los fixtures de T002. Deben fallar
  antes de T004.
  - `GoVersion`:
    - con línea `go 1.27.0`, la devuelve;
    - sin línea `go`, devuelve `1.16`.
  - `CompareGo`, con la regla "`1.27` < `1.27rc1` < `1.27.0` < `1.27.1` < `1.28`".
  - `ParseSum`: ignora las líneas `/go.mod`.
  - `ParseModulesTxt`: módulos, el reemplazo local con `Replace` relativo, y las líneas `##`
    ignoradas.
  - `EscapePath("example.com/Upper") == "example.com/!upper"`.
  - `HashZip` igual al `h1:` del `go.sum` del fixture, y distinto si cambia un byte.
- [X] T004 Implementar `internal/gomod/gomod.go`, sin `golang.org/x/mod` (D3):
  - abre con `// Package gomod …`, que cite specs/013;
  - funciones: `GoVersion`, `CompareGo`, `ParseSum`, `Module{Path, Version, Replace}`,
    `ParseModulesTxt`, `EscapePath`, `HashZip`;
  - `HashZip` sigue el algoritmo `dirhash.Hash1`: por cada archivo del zip, en orden de nombre,
    la línea `<sha256 hex>  <nombre>\n`; luego el sha256 de esas líneas, en base64 con prefijo
    `h1:`;
  - rechaza nombres con `\n`.

### Lockfile

- [X] T005 [P] Ampliar `internal/lock/lock_test.go`:
  - `vendor_sha256` válido;
  - `vendor_sha256` junto a `zigdeps_sha256` → error ("Excluyente con `zigdeps_sha256`");
  - `Dep` de Go con `version`, `url`, un `hash` `h1:` y `sha256`;
  - un reemplazo local sin `url`, `hash` ni `sha256` al final, ordenado por `Name`;
  - `Components()` devuelve `{"zigdeps": …}`, `{"vendor": …}` o vacío;
  - `Equal` distingue `VendorSHA256`;
  - un lockfile de ghostty (`zigdeps_sha256`) se lee y se escribe sin cambios.
- [X] T006 En `internal/lock/lock.go`:
  - agregar `VendorSHA256 string` (`yaml:"vendor_sha256,omitempty"`) y `Dep.Version`
    (`yaml:"version,omitempty"`);
  - agregar el método `Entry.Components() map[string]string`;
  - `wellFormed`:
    - `vendor_sha256` es hex64 y excluyente con `zigdeps_sha256`;
    - `URL`, `Hash` y `SHA256` son requeridos salvo en una dependencia sin `Hash` ni `URL`
      (reemplazo local);
    - el orden es por `Hash` estrictamente creciente, con los reemplazos locales al final por
      `Name`;
  - `Equal` compara `VendorSHA256`.

### Manifiesto y esquema

- [X] T007 [P] Ampliar `internal/manifest/phase009_test.go` (o un `phase013_test.go` nuevo) con
  las reglas de data-model §Manifiesto y los mensajes de contracts/level2-go.md §1:
  - `deps` sin `toolchain` → `deps: requiere toolchain`;
  - `manager: go` con `toolchain.name: zig` → `deps.manager: con manager go, toolchain.name debe ser go (es
    zig)`;
  - `manager: go` con `skip` o con `exclude_paths` → `deps.<campo>: no aplica con manager go (el
    conjunto vendorizado ya es el mínimo)`;
  - `license_exceptions[].dependency: github.com/foo/bar` válido con `manager: go`;
  - el manifiesto de ghostty sigue siendo válido.
- [X] T008 En `schema/manifest.v1.schema.json`:
  - `deps.manager` pasa a enum `["zig", "go"]`;
  - los patrones de la clave de `deps.skip` y de `license_exceptions[].dependency` pasan a
    `^[A-Za-z0-9_.@~/+-]+$`;
  - las descripciones dejan de nombrar solo build.zig.zon ("nombre en build.zig.zon (zig) o ruta
    de módulo (go)").
- [X] T009 En `internal/manifest/types.go` y `semantic.go`:
  - corregir los comentarios de `Deps.Manager`, `Deps.Skip` y `LicenseException.Dependency`;
  - en `phase009`, las reglas de T007 (`deps` requiere `toolchain`; con `go`, el nombre del
    toolchain es `go` y no hay `skip` ni `exclude_paths`).

### Interfaz de gestores y componentes

- [X] T010 Crear `internal/build/deps.go` con la interfaz `depsManager` de data-model
  §Gestor: `Component()`, `Resolve(...)`, `DepDir(out, d)` y `BuildEnv()`.
  - `zigManager` envuelve sin cambios la resolución actual de `resolveDeps` (`lock2.go:128-177`):
    - `Component()` = `"zigdeps"`;
    - `DepDir` = `<out>/<d.Hash>`;
    - `BuildEnv` vacío.
  - `managerFor(m *manifest.Manifest) depsManager`.
  - En `internal/build/env.go`, `ZigFetcher` se queda y se suma `GoFetcher` (una fábrica por
    gestor; ninguna prueba usaba `ZigFetcher`, así que renombrarlo no aportaba nada).
- [X] T011 Hacer que `internal/build/lock2.go` (`lockLevel2`, `resolveDeps`, nombre del componente
  y archivo `work/<componente>.tar.xz`), `internal/build/level2.go` (`level2Extras`: comparación
  con el lockfile y `components`) y `internal/build/depslicense.go` usen `managerFor(m)` y
  `DepDir`, en lugar de `"zigdeps"`, `ZigdepsSHA256` y `filepath.Join(dir, d.Hash)`. El sha256 del
  componente se guarda en el campo que corresponde al gestor. Comprobar además que
  `entry.Components()` corresponde a `managerFor(m).Component()` (o está vacío si el gestor no
  produjo componente), con el mensaje de research D5: `lockfile: tiene <clave>, el gestor
  <manager> usa <componente> (ejecuta lock)`.
- [X] T012 [P] Sustituir el `"zigdeps"` fijo por `entry.Components()` en
  `internal/build/hosted.go:212-216`, `internal/repo/inputs.go:193-206` e
  `internal/ci/accept.go:396-399`.
- [X] T013 [P] Disposición del toolchain (D2):
  - en `internal/srcbuild/srcbuild.go`, PATH = `/opt/toolchain/bin:/opt/toolchain:…`;
  - en `internal/supply/zigdeps.go`, el contenedor de resolución también pone `bin/` en el
    PATH;
  - borrar `ToolchainBinary` de `internal/supply/toolchain.go` y corregir el comentario de
    `ExtractToolchain`;
  - agregar `Spec.Env []string` en `srcbuild`, que se suma al entorno del build.
- [X] T014 Comprobar que no hay regresión:
  - `go test ./internal/lock/ ./internal/manifest/ ./internal/build/ ./internal/supply/ ./internal/srcbuild/`;
  - `go test -tags integration ./internal/repo/ ./internal/ci/`;
  - las pruebas de Zig (`zigdeps_test.go`, `depslicense_test.go`, `TestPublishLevel2Components`,
    `TestGhosttyManifest`) pasan sin cambiar sus expectativas.

**Checkpoint**: Zig funciona igual por la interfaz nueva; Go aún no existe.

---

## Phase 3: User Story 1 - Publicar un programa en Go compilado desde el fuente (P1) 🎯 MVP

**Goal**: un manifiesto con `deps.manager: go` se resuelve, se verifica, se compila sin red dos
veces y se publica con el componente `vendor`.

**Independent Test**: lock y build de un paquete de prueba en Go con el resolvedor falso dan
`vendor_sha256`, el componente `vendor` en el paquete fuente y el entorno de Go en el
contenedor. Un hash distinto o un Go más nuevo fallan antes de compilar.

### Tests

- [X] T015 [P] [US1] Escribir `internal/supply/gomod_test.go`. Deben fallar antes de T017.
  - Usa un fetcher falso que escribe `vendor/` y la caché `cache/download/<ruta escapada>/@v/<v>.zip`
    con los zips de T002.
  - Casos:
    - todo verifica → lista ordenada según data-model §Lockfile, con `URL` del proxy y `SHA256`
      del zip;
    - zip con otro `h1:` → `HashMismatchError` con el mensaje "módulo <ruta>@<versión>: go.sum
      dice <h1>, el archivo da <h1>";
    - módulo ausente de `go.sum` → "módulo <ruta>@<versión>: no está en go.sum";
    - reemplazo local sin hash ni URL;
    - reemplazo hacia otro módulo: se verifica con el hash de `example.com/new@v1.1.0` y registra
      `Name: example.com/old` con la URL de `new` (research D3 punto 5);
    - `modules.txt` sin módulos externos, o solo con reemplazos locales → "<p> <v>: no hay módulos
      externos que vendorizar; quita deps del manifiesto";
    - un fetcher que modifica `go.sum` → "go.sum cambió al vendorizar: upstream no lo tiene
      completo";
    - fuente con `vendor/` propio → se ignora y sale el árbol regenerado (cambió el 2026-12-26;
      antes fallaba, research D4);
    - dos corridas dan el mismo `TreeSHA256` del `vendor/`.
- [X] T016 [P] [US1] Escribir `internal/build/level2_go_test.go`. Deben fallar antes de T019.
  - Usa un manifiesto de nivel 2 con `manager: go` y el `DepsFetcher` falso de Go.
  - Casos:
    - `lock` escribe `toolchain`, `signatures`, `deps` con `version` y `vendor_sha256`;
    - `level2Extras` produce `components = {"vendor": …}` y exige que lista y sha256 coincidan
      con el lockfile;
    - un `go.mod` con `go 1.99` falla con el mensaje D7 / contracts §3 ("go.mod de <p> <v> pide
      Go 1.99; el manifiesto declara <y> (sube toolchain.version y ejecuta lock)");
    - el `srcbuild.Spec.Env` contiene `GOTOOLCHAIN=local` y `GOPROXY=off`;
    - un manifiesto con `manager: go` y un lockfile con `zigdeps_sha256` falla con "lockfile:
      tiene zigdeps, el gestor go usa vendor (ejecuta lock)".

### Implementation

- [X] T017 [US1] Implementar `internal/supply/gomod.go` (D3):
  - `GoFetcher` (interfaz) y `ContainerGoFetcher`:
    - imagen `debfactory-zigfetch`, renombrada `debfactory-depsfetch` con su alias, la misma
      Debian trixie con ca-certificates;
    - red bridge y uid del host;
    - el fuente montado en `/src`, el toolchain de solo lectura en `/opt/toolchain` y la caché en
      `/cache`;
    - `/opt/toolchain/bin/go mod vendor -o /out/vendor` con `GOTOOLCHAIN=local`,
      `GOFLAGS=-mod=mod`, `GOPROXY=https://proxy.golang.org`, `GOSUMDB=sum.golang.org`,
      `GONOSUMDB=`, `GOPRIVATE=`, `GOINSECURE=`, `GOMODCACHE=/cache/gomod`,
      `GOCACHE=/tmp/gocache` y `HOME=/tmp`.
  - `ResolveGoModules(src string, f GoFetcher, out, cache string) ([]lock.Dep, error)`:
    - rechaza un fuente que ya trae `vendor/modules.txt`;
    - lee `go.sum` y `vendor/modules.txt` con `internal/gomod`;
    - monta `go.sum` de solo lectura (o compara su sha256 antes y después) y falla con "go.sum
      cambió al vendorizar: upstream no lo tiene completo" si `go` lo modificó;
    - verifica el `HashZip` de cada módulo no local contra `go.sum` (para un reemplazo hacia
      otro módulo, la ruta y la versión del reemplazo, research D3 punto 5);
    - falla con "<p> <v>: no hay módulos externos que vendorizar; quita deps del manifiesto" si
      no queda ningún módulo que bajar;
    - arma `lock.Dep{Name, Version, URL: https://proxy.golang.org/<EscapePath>/@v/<v>.zip,
      Hash, SHA256}`;
    - ordena según T006.
- [X] T018 [US1] Implementar `goManager` en `internal/build/deps.go`:
  - `Component()` = `"vendor"`;
  - `DepDir` = `<out>/vendor/<d.Name>`;
  - `BuildEnv()` = `GOTOOLCHAIN=local` y `GOPROXY=off`;
  - `Resolve`:
    - verifica la versión de Go (D7: `gomod.GoVersion` del `go.mod` del fuente frente a
      `toolchain.version` con `CompareGo`);
    - llama a `supply.ResolveGoModules` con la caché `<caché>/gomod`;
    - con `want` no vacío, exige la igualdad.

  Registrarlo en `managerFor`.
- [X] T019 [US1] Conectar el gestor de Go a la compilación:
  - en `internal/build/level2.go`, pasar `managerFor(m).BuildEnv()` a `srcbuild.Spec.Env` (local)
    y lo mismo en `internal/build/hosted.go` (`Level2BuildOne`);
  - poner `Manager` en el `DepsReport`.
- [X] T020 [P] [US1] En `internal/supply/report.go`, agregar `DepsReport.Manager string`
  (`json:"manager,omitempty"`). La página de procedencia (`internal/ci/provenance.go`) muestra
  "Dependencias (<manager>): N verificadas" cuando hay manager. Ajustar su prueba.
  *(Hecho: `provenance.json` guarda el `supply.json` tal cual, con `manager`; el texto de la
  página lo genera opentepache/site, fuera de este repo.)*
- [X] T021 [US1] En `internal/build/lockcmd.go`, `diff()` informa:
  - `vendor_sha256`;
  - los módulos agregados, quitados y con versión cambiada (por `Name`);
  - el resumen de contracts/level2-go.md §3 ("toolchain go <v>: … (firma gpg … ok)", "módulos de
    go: N verificados contra go.sum (vendor <sha256>)").

  Ajustar `lockcmd_test.go`.
- [X] T022 [US1] Correr `go test ./internal/gomod/ ./internal/supply/ ./internal/build/` y
  `go test -tags integration ./internal/repo/ ./internal/ci/`.
- [X] T023 [US1] Agregar en `internal/repo/level2_test.go` un caso con el componente `vendor`,
  generalizando `installLevel2With` para que reciba el nombre del componente. Agregar en
  `internal/ci` (prueba de aceptación de la PC) un caso que rechaza un `.orig-vendor.tar.xz` con
  otro sha256 que `vendor_sha256`.

**Checkpoint**: US1 completa con resolvedor falso; el camino real se prueba en el e2e (US3).

---

## Phase 4: User Story 2 - Licencias de todos los módulos (P1)

**Goal**: cada módulo del componente `vendor` pasa el gate de la fase 009, y `lock` lista las
licencias por módulo.

**Independent Test**: con el fetcher falso:
- un módulo sin LICENSE falla nombrando el módulo;
- con una excepción declarada, pasa;
- una excepción para un módulo inexistente falla.

### Tests

- [X] T024 [P] [US2] Ampliar `internal/build/depslicense_test.go` con un `vendor/` de Go:
  - el texto se busca en `vendor/<ruta>` (LICENSE en la raíz del módulo);
  - un módulo anidado (`example.com/a` y `example.com/a/sub`) no hereda la licencia del otro;
  - un módulo sin licencia → error con la ruta;
  - una excepción con `dependency: example.com/a` y `file: NOTICE` pasa;
  - una excepción con `dependency: example.com/nope` → error de excepción sin dependencia.

### Implementation

- [X] T025 [US2] En `internal/build/depslicense.go`, buscar los textos en `mgr.DepDir(dir, d)` y
  emparejar las excepciones por `d.Name`, que para Go es la ruta del módulo. Devolver además el
  mapa licencia → módulos para el informe de `lock`.
- [X] T026 [US2] En `internal/build/lockcmd.go`, imprimir al final de `lock` "licencias de los
  módulos:" agrupadas por SPDX (contracts §3). Solo se imprime con `manager: go`; ghostty no
  cambia su salida. Es el insumo para el `debian/copyright` del mantenedor (FR-008).

**Checkpoint**: US1 y US2 juntas permiten publicar un programa en Go con licencias verificadas.

---

## Phase 5: User Story 3 - Cualquiera recompila el paquete fuente (P2)

**Goal**: el paquete fuente de un programa en Go lleva todo lo necesario (componente `vendor`,
toolchain con firma GPG y su llave), y la guía de recompilación da el mismo `.deb`.

**Independent Test**: `TestE2ELevel2Go` sigue la guía desde el `.dsc` publicado y obtiene el
mismo sha256.

### Tests

- [X] T027 [P] [US3] Ampliar `internal/build` (prueba de `toolchainFile`) y
  `internal/srcpkg/srcpkg_test.go`:
  - con `signing.gpg`, `debian/upstream/toolchain` tiene `gpg_fingerprint`,
    `gpg_key: debian/upstream/toolchain-key.asc` y `asc` por arquitectura (contracts §5);
  - la llave de `key_file` se copia a `debian/upstream/toolchain-key.asc`;
  - con minisign, el formato no cambia.

### Implementation

- [X] T028 [US3] Ampliar `toolchainFile` en `internal/build/lock2.go` con el formato GPG de
  contracts §5. Pasar la llave en `srcpkg.Input` (campo nuevo `ToolchainKey`, ruta en el host) y
  copiarla en `srcpkg.Prepare` (`internal/srcpkg/srcpkg.go`).
- [X] T029 [US3] Ampliar el paso `debfactory:toolchain` de
  `testdata/project/docs/recompilar-nivel2.md` según contracts §6:
  - `tar -xf`;
  - instalar `gpg gpgv` junto a `curl minisign xz-utils` en el `apt-get install` del paso;
  - verificación con `gpg --dearmor` y `gpgv --status-fd 1` cuando hay `gpg_fingerprint`;
  - enlaces de `/opt/toolchain/*` y `/opt/toolchain/bin/*`.

  En el paso de compilación, exportar `GOTOOLCHAIN=local` y `GOPROXY=off`. Debe seguir pasando
  `TestE2ERebuildToolchain` (Zig).
- [X] T030 [US3] Crear el fixture `testdata/fixtures/level2-go/`:
  - el programa:
    - `tepache-hello-go/` con `main.go`, que imprime un saludo partido con `shlex.Split`;
    - `go.mod` (`go 1.27.0`, `require github.com/google/shlex`) y `go.sum`;
    - LICENSE MIT;
  - el tarball `tepache-hello-go-1.0.0.tar.gz`;
  - `debian/`:
    - `control`, sin `golang` en `Build-Depends`;
    - `rules`, con la plantilla de contracts §2;
    - `copyright`, con `Files: vendor/*`;
    - `source/format` 3.0 (quilt);
  - el manifiesto `tepache-hello-go.yaml`:
    - toolchain go 1.27.5 con la firma gpg de D1;
    - `deps.manager: go`;
    - solo trixie y amd64, con motivo;
  - `google-linux-signing-key.asc`;
  - el lockfile, generado con `debfactory lock` contra el upstream real.
- [X] T031 [US3] Escribir `internal/repotest/level2go_test.go` (`//go:build e2e`) con
  `TestE2ELevel2Go`, siguiendo el modelo de `toolchain_test.go`:
  - `lock` y build doble con dos `.deb` idénticos;
  - el `.dsc` tiene `.orig-vendor.tar.xz`;
  - `debian/upstream/toolchain` tiene `gpg_fingerprint`;
  - seguir la guía (`debfactory:<paso>`) da el mismo sha256;
  - lintian e instalación pasan.

  El nombre entra en el patrón `Level2` de `just e2e`.

**Checkpoint**: la garantía de transparencia (principio VII) cubre Go.

---

## Phase 6: User Story 4 - Nuevas versiones sin trabajo manual (P2)

**Goal**: subir la versión de un programa en Go es `lock` y un PR. Si upstream pide un Go más
nuevo, el error dice qué hacer.

**Independent Test**: en una prueba de `lock`, el fixture pasa a una versión con un módulo
nuevo y otro quitado. El lockfile y el diff lo reflejan, y el build verifica el módulo nuevo.

- [X] T032 [P] [US4] En `internal/build/lockcmd_test.go`, probar un cambio de versión con el
  fetcher falso:
  - un módulo agregado, uno quitado y uno con versión cambiada aparecen en el diff;
  - `vendor_sha256` cambia;
  - un build con el lockfile viejo falla por diferencia de lista.
- [X] T033 [US4] Comprobar que el detector de versiones (`internal/watch`) y el flujo del PR no
  necesitan nada propio de Go. Un manifiesto de nivel 2 con `manager: go` debe proponerse igual
  que ghostty; agregar un caso en la prueba de `watch` si hace falta.

---

## Phase 7: Polish & Cross-Cutting

- [X] T034 [P] Agregar `internal/gomod/` a `build-paths.txt`, en el grupo de lockfile y
  verificación de upstream.
- [X] T035 [P] Actualizar la documentación:
  - `docs/operacion-ci.md`:
    - §9: "dependencias del lenguaje", con la caché `<caché>/gomod` además de `zigdeps`;
    - §10: nuevo apartado "Paquetes de nivel 2 en Go", con manifiesto, llave de Google,
      plantilla de `debian/rules` (contracts §2), licencias y `debian/copyright`, versión de Go
      (D7), `override_dh_dwz` y telemetría por `ldflags`;
  - `CLAUDE.md`: en el mapa del código, `gomod` junto a `zon`.
- [X] T036 [P] Agregar a `specs/009-hosted-hardened-builds/spec.md`, en FR-002 y FR-027, una nota:
  "ampliado a Go en specs/013".
- [X] T037 Correr `just check` (gofmt, vet, `go test ./...`, integración, `ci-lint`, `validate`).
- [X] T038 Correr `just e2e`, que incluye `TestE2ELevel2Go`, `TestE2ERebuildToolchain` y
  `TestE2ELevel2`. Comprobar SC-006 con `go test -tags e2e -run TestE2EGhosttyLocal
  ./internal/repotest/`: mismo lockfile y mismo sha256 que antes.
- [ ] T039 Tras integrar, en `packages` (PRs aparte, con confirmación del mantenedor y commits
  firmados):
  - subir `debfactory.version`;
  - PR de `packages/lazysql/`: manifiesto, llave, `debian/`, lockfile y excepciones (quickstart
    §5);
  - comprobar SC-001…SC-003 en el PR y SC-002 tras publicar.

---

## Dependencies & Execution Order

- **Phase 1 → Phase 2**: T002 alimenta T003 y T015.
- **Phase 2**: bloquea todo.
  - T003 → T004.
  - T005 → T006.
  - T007 → T008 → T009.
  - T010 → T011.
  - T012 y T013 en paralelo con T011.
  - T014 cierra la fase.
- **US1** depende de la fase 2.
  - T015 → T017.
  - T016 → T018 → T019.
  - T020, T021 y T023 después de T018.
- **US2** depende de T018, porque usa `goManager.DepDir`.
- **US3** depende de US1 y US2: el e2e necesita el camino completo. T027 y T028 pueden ir antes.
- **US4** depende de T021.
- **Polish** al final. T039 solo después de integrar el PR de debfactory.

## Parallel Example

```text
# Fase 2, en paralelo:
T003 (gomod_test.go)  T005 (lock_test.go)  T007 (manifest tests)  T013 (PATH bin/)
# US1, en paralelo tras la fase 2:
T015 (supply/gomod_test.go)  T016 (build/level2_go_test.go)  T020 (report.go)
```

## Implementation Strategy

1. **MVP**: fases 1, 2 y 3 (US1). Go se resuelve, verifica y compila con el resolvedor falso,
   sin romper Zig.
2. **US2**: con ella ya se puede publicar lazysql (principio IV).
3. **US3**: con el e2e real; valida el camino completo con red y la guía de terceros.
4. **US4** y Polish. Un solo PR en debfactory; luego `packages`.
