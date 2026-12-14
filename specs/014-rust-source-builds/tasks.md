# Tasks: Nivel 2 para programas en Rust

**Input**: los documentos de `specs/014-rust-source-builds/`: plan, research D1–D12, data-model,
contracts/level2-rust.md y quickstart.

**Tests**: sí. El proyecto exige pruebas sin servicios reales (con fixtures y un resolvedor falso),
y el quickstart define pruebas unitarias, de integración y e2e.

**Organization**: por historia de la spec.
- La fase 2 agrega el formato de cargo, el lockfile y el esquema sin cambiar Zig ni Go.
- US1 resuelve y compila con cargo.
- US2 limita el paquete fuente a lo que se compila: cierre, stubs, compilaciones, binarios
  quitados y regenerados.
- US3 cubre las licencias.
- US4 cubre la recompilación por terceros y el e2e.
- US5 cubre las versiones nuevas.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Leer, para ubicar dónde entra cargo, lo que dejó la fase 013:
  - `internal/build/deps.go`, `lock2.go`, `level2.go`, `hosted.go`, `depslicense.go`,
    `lockcmd.go` y `env.go`;
  - `internal/supply/gomod.go`, `toolchain.go` y `report.go`;
  - `internal/lock/lock.go`, `internal/manifest/types.go` y `semantic.go` (`phase009`);
  - `internal/srcpkg/srcpkg.go` y `internal/srcbuild/srcbuild.go` (`buildScript`);
  - `testdata/project/docs/recompilar-nivel2.md` e `internal/repotest/level2go_test.go`.

  Comprobar también que `go.mod` no trae ninguna biblioteca de TOML. Si no la trae, `cargolock`
  lleva un lector mínimo y no se agrega ninguna dependencia (research D3).
- [X] T002 [P] Crear los fixtures de `testdata/cargo/`:
  - `Cargo.lock` v4 con:
    - dos crates de crates.io con `checksum`;
    - el mismo crate en dos versiones;
    - un crate de git (`git+https://example.com/r?rev=abc#<40 hex>`);
    - un crate local sin `source`;
  - otro `Cargo.lock` v3 equivalente;
  - `Cargo.toml` con `rust-version = "1.95"` en `[package]`, otro con `[workspace.package]` y otro
    sin `rust-version`;
  - un `.cargo-checksum.json`;
  - una salida de `cargo tree --prefix none -f '{p}'` con duplicados, `(*)` y `(proc-macro)`;
  - un instalador de Rust mínimo (`rust-installer-version`, `components` con `rustc`, `cargo` y
    `rust-std-x86_64-unknown-linux-gnu`, con archivos de prueba y sus `manifest.in`) y un
    componente `rust-std-wasm32-wasip1` mínimo, empaquetados como `.tar.xz`. Estos dos los
    generan las pruebas en un directorio temporal: el repositorio no guarda tarballs.

  En `testdata/cargo/README.md` va cómo regenerarlos.

---

## Phase 2: Foundational (cargo sin cambiar Zig ni Go)

**Purpose**: el formato de cargo, el lockfile, el esquema y el toolchain con componentes. Esta fase
bloquea todas las historias. Al terminar, ghostty, `level2-zig` y `level2-go` MUST dar el mismo
resultado que antes.

### `internal/cargolock` (nuevo, puro)

- [X] T003 [P] Escribir `internal/cargolock/cargolock_test.go` con los fixtures de T002. Debe fallar
  antes de T004. Casos (data-model §Crates):
  - `ParseLock` con v3 y v4: nombre, versión, `Source` y `Checksum`;
  - `Source.Kind()`: `registry`, `git` o `local`;
  - `GitURL()` sin `?rev=` y `GitCommit()`; con un commit corto, error;
  - `RustVersion` en `[package]`, en `[workspace.package]` y vacío;
  - `CompareRust`: `1.95` = `1.95.0` < `1.99.1` < `1.100.0`;
  - `ReadChecksum` y `WriteChecksum` hacen el viaje completo; `files` sale ordenado;
  - `ParseTree` sin duplicados ni marcas;
  - `ConfigKeys` de un `.cargo/config.toml` con `[source.crates-io]`, `[patch.crates-io]`, `[env]`,
    `[target.x86_64-unknown-linux-gnu]` con `linker` y `rustflags`, y `[build]`: devuelve las
    claves completas y los valores;
  - `BuildArgs`:
    - `{targets: [wasm32-wasip1], packages: [a, b]}` → `--target wasm32-wasip1 -p a -p b`;
    - `{packages: [z], default_features: false, features: [x, y]}` →
      `-p z --no-default-features --features x,y`;
    - vacío → sin argumentos (cargo compila lo de siempre).
- [X] T004 Implementar `internal/cargolock/cargolock.go`. Abre con `// Package cargolock …` y cita
  specs/014. Contiene las funciones de data-model §Crates:
  - el lector de TOML se limita a lo que usan `Cargo.lock` (`[[package]]` con claves de cadena),
    `Cargo.toml` (`rust-version` en `[package]` o en `[workspace.package]`) y `.cargo/config.toml`
    (tablas, tablas en línea, cadenas y listas de cadenas, para `ConfigKeys`);
  - rechaza lo que no entiende con un error claro, nunca adivina.

### Lockfile

- [X] T005 [P] Ampliar `internal/lock/lock_test.go`:
  - `toolchain_components` válido (URL → hex64);
  - `deps` de cargo con `Hash` `sha256:` y `git:` ordenadas por `Name` y `Version`;
  - el mismo orden con un par repetido o desordenado → error;
  - un lockfile de ghostty (orden por `Hash`) y uno de Go se leen y se escriben sin cambios;
  - `Equal` distingue `ToolchainComponents`.
- [X] T006 En `internal/lock/lock.go`:
  - agregar `ToolchainComponents map[string]string`
    (`yaml:"toolchain_components,omitempty"`);
  - en `wellFormed`, si todos los `Hash` empiezan por `sha256:` o `git:`, exigir el orden
    estricto por `(Name, Version)`; si no, mantener el de siempre (data-model §Lockfile);
  - validar que los valores de `toolchain_components` son hex64;
  - en `Equal`, comparar los componentes.

### Manifiesto y esquema

- [X] T007 [P] Escribir `internal/manifest/phase014_test.go` con las reglas de data-model
  §Manifiesto y los mensajes de contracts §1:
  - `cargo` con un toolchain `go` → error;
  - `builds` o `remove` sin cargo → error;
  - `regenerated` sin cargo → error;
  - `skip` o `exclude_paths` con cargo → error;
  - `name` repetido;
  - objetivo `wasm32-wasip1` sin `rust-std-wasm32-wasip1` en `toolchain.components` → error;
  - componente con `{{arch}}` o de otro host → error;
  - componente sin `signature` con `signing.gpg` → error;
  - rutas con `..`, comodines, `debian/` o `vendor/`, y `reason` corto → error;
  - el manifiesto del contrato §1 (Zellij) es válido;
  - ghostty y el fixture de Go siguen válidos.
- [X] T008 En `schema/manifest.v1.schema.json`:
  - `deps.manager` pasa a `["zig", "go", "cargo"]`;
  - agregar `deps.builds[]` (`name`, `targets`, `packages`, `default_features`, `features`, con
    los patrones de data-model);
  - agregar `deps.remove[]` y `regenerated[]` (`{path, reason}`);
  - agregar `toolchain.components[]` (`{url, signature}`);
  - las descripciones citan specs/014.
- [X] T009 En `internal/manifest/types.go` y `semantic.go`:
  - tipos nuevos:
    - `CargoBuild{Name, Targets, Packages, DefaultFeatures *bool, Features}`;
    - `PathReason{Path, Reason}`;
    - `ToolchainComponent{URL, Signature}`;
  - campos nuevos: `Deps.Builds`, `Deps.Remove`, `Manifest.Regenerated` y `Toolchain.Components`;
  - las reglas de T007 en `phase009`, o en una función `phase014` que se llame desde ahí;
  - `debian/rules` con cargo MUST contener `include debian/upstream/cargo.mk`,
    `--config debian/upstream/cargo-config.toml` y `$(CARGO_BUILD_<NOMBRE>)` por cada
    compilación. Sin `builds`, la compilación implícita se llama `main` (`$(CARGO_BUILD_MAIN)`).

### Toolchain con componentes

- [X] T010 [P] Escribir pruebas de `internal/supply/toolchain_test.go` con los instaladores de T002:
  - `ExtractToolchain` con el instalador deja `bin/rustc`, `bin/cargo` y
    `lib/rustlib/x86_64-unknown-linux-gnu`, sin `manifest.in`, `install.sh` ni `rust-docs`;
  - con el componente `rust-std-wasm32-wasip1`, deja además `lib/rustlib/wasm32-wasip1`;
  - si falta `rust-std-<triple>` → error que lo nombra;
  - un tarball de Zig o de Go se extrae igual que hoy.
- [X] T011 Implementar en `internal/supply/toolchain.go`:
  - nueva firma `ExtractToolchain(ctx, tarball, dst, triple string, components []string)`
    (research D2);
  - actualizar sus llamadas en `internal/build`, pasando `""` y `nil` cuando no es Rust;
  - `FetchToolchainComponents(ctx, f, v, t, want map[string]string)`: baja cada componente,
    verifica su sha256 y su firma GPG con la llave del toolchain, y devuelve los sha256 del
    archivo y de la firma.
- [X] T012 En `internal/build/lock2.go` y `level2.go`:
  - bajar y verificar `toolchain.components` en `lock`, que escribe `ToolchainComponents` y
    `Signatures`;
  - en el build, exigir que coincidan con el lockfile;
  - pasar sus rutas y el triple (`arch_map`) a `ExtractToolchain`. Lo mismo en `hosted.go`.
- [X] T013 Comprobar que no hay regresión:
  - `go test ./internal/lock/ ./internal/manifest/ ./internal/build/ ./internal/supply/`;
  - `go test -tags integration ./internal/repo/ ./internal/ci/`;
  - las pruebas de Zig y de Go pasan sin cambiar sus expectativas.

**Checkpoint**: el formato, el lockfile, el esquema y el toolchain de Rust existen. cargo todavía no
resuelve nada.

---

## Phase 3: User Story 1 - Publicar un programa en Rust compilado desde el fuente (P1) 🎯 MVP

**Goal**: un manifiesto con `deps.manager: cargo` se resuelve, se verifica, se compila sin red dos
veces y se publica con el componente `vendor`. En esta fase el cierre todavía es el vendor completo;
lo filtra US2.

**Independent Test**: `lock` y `build` de un paquete de prueba con el resolvedor falso dan
`vendor_sha256`, `cargo-config.toml` y el entorno de cargo en el contenedor. Un hash distinto, un
archivo de git cambiado o un Rust más nuevo fallan antes de compilar.

### Tests

- [X] T014 [P] [US1] Escribir `internal/supply/cargo_test.go`. Debe fallar antes de T016. Usa un
  `CargoFetcher` falso que escribe un `vendor/` (con los nombres de directorio de cargo, research
  D3), la caché `registry/cache/…/<n>-<v>.crate` y un clon del repositorio git en el commit.
  Casos:
  - todo verifica → lista ordenada (T006), con `URL` de static.crates.io, `Hash` `sha256:` y
    `SHA256`;
  - un `.crate` con otro sha256 → `HashMismatchError` con el mensaje del contrato §3;
  - `vendor/<crate>` con un archivo distinto al del `.crate` → error;
  - crate de git con un archivo distinto → "no coincide con el commit";
  - crate de git con un archivo de más → "no está en el commit";
  - `Cargo.toml` y `.cargo-checksum.json` distintos no fallan;
  - un archivo que falta (excluido por el paquete) no falla;
  - commit corto → error;
  - `rev-parse` distinto del lock → error;
  - un fuente con `vendor/` → error;
  - un fuente sin `Cargo.lock` → `el fuente de <p> <v> no trae Cargo.lock`;
  - `.cargo/config.toml` del fuente (research D3 punto 5, contrato §3):
    - con `[source.crates-io] replace-with` → error con archivo y clave;
    - con `[patch.crates-io]` → error;
    - con `target.x86_64-unknown-linux-gnu.linker` → error;
    - con `[env] CC = …` → error;
    - con `build.rustflags = ["-C", "linker=…"]` o `["-Clink-arg=-fuse-ld=mold"]` → error;
    - un `.cargo/config` sin extensión con `[source]` → error;
    - con solo `[build] rustflags = ["-C", "target-cpu=x86-64-v2"]` y `[alias]` → pasa;
  - un `Cargo.lock` sin crates externos → "no hay crates externos…";
  - el mapa crate → directorio sale bien con un crate duplicado (`<n>-<v>`);
  - dos corridas dan el mismo `TreeSHA256`.
- [X] T015 [P] [US1] Escribir `internal/build/level2_cargo_test.go`. Debe fallar antes de T018.
  Usa un manifiesto con `manager: cargo` y el fetcher falso. Casos:
  - `lock` escribe `toolchain`, `toolchain_components`, `signatures`, `deps` y `vendor_sha256`;
  - `level2Extras` da `components = {"vendor": …}` y los extras `debian/upstream/cargo.mk` y
    `debian/upstream/cargo-config.toml` (este con `directory = "../vendor"` y la sustitución de
    `crates-io` y de cada repositorio git);
  - `rust-version = "1.100"` falla con el mensaje D7 del contrato §3;
  - `srcbuild.Spec.Env` contiene `CARGO_NET_OFFLINE=true`;
  - un lockfile con `zigdeps_sha256` falla con el mensaje de `checkComponents`.

### Implementation

- [X] T016 [US1] Implementar `internal/supply/cargo.go` (D3):
  - `CargoFetcher` (interfaz) y `ContainerCargoFetcher`:
    - imagen `debfactory-depsfetch` con red bridge y el uid del host;
    - `/src`, `/opt/toolchain` (solo lectura) y `/cache` montados;
    - `CARGO_HOME=/cache/cargo`, `HOME=/tmp` y `PATH=/opt/toolchain/bin:…`;
    - corre `cargo vendor --locked /out/vendor`, guarda su salida (la sustitución de fuentes) y
      clona cada repositorio git con `git fetch --depth 1 <url> <commit>` en `/out/git/<commit>`.
  - `checkCargoConfig(src)`, que se llama antes del vendor y aplica la regla de research D3 punto 5
    con `cargolock.ConfigKeys`. No admite excepciones. `cargo vendor` corre además con `--config`
    que fija crates.io como origen.
  - `ResolveCargoCrates(src string, f CargoFetcher, out, cache string) (*CargoResult, error)`.
    `CargoResult` tiene: `Deps`, `Dirs` (crate → directorio), `SourceReplacement` y `GitRoots`
    (commit → directorio del clon).
    - Verifica cada crate de crates.io contra `Cargo.lock` y su `.crate`, y cada crate de git
      contra su clon (D3, puntos 2 y 3).
    - Usa `internal/cargolock`.
    - En esta fase, todos los crates del lock son el cierre; T024 los filtra.
- [X] T017 [US1] Agregar a `internal/build/deps.go` el gestor `cargoManager`:
  - `Component()` devuelve `"vendor"`;
  - `DepDir` usa el mapa `Dirs`;
  - `BuildEnv()` devuelve `CARGO_NET_OFFLINE=true`;
  - `Resolve`:
    - comprueba la versión de Rust (D7, `cargolock.RustVersion` frente a `toolchain.version`);
    - llama a `supply.ResolveCargoCrates` con `<caché>/cargo`;
    - si `want` no está vacío, exige que coincidan.

  Registrarlo en `managerFor`, y agregar `CargoFetcherFactory` en `internal/build/env.go`.
- [X] T018 [US1] Generar los extras del paquete fuente:
  - `cargo.mk`, con `CARGO_BUILD_<NOMBRE> := <cargolock.BuildArgs>` por compilación; las de Linux
    sin `--target`;
  - `cargo-config.toml`, con la sustitución de fuentes apuntando a `../vendor`.

  Pasarlos por `srcpkg.Input` (un campo `UpstreamFiles map[string][]byte` o el mecanismo que ya
  usa la llave del toolchain) a `debian/upstream/` en `internal/srcpkg/srcpkg.go`, tanto en el
  camino local (`level2.go`) como en el hospedado (`hosted.go`). Las variables van ordenadas, para
  que el resultado sea reproducible.
- [X] T019 [P] [US1] En `internal/supply/report.go`, que `DepsReport.Manager` admita `cargo` y se
  agregue `Git int` (`json:"git,omitempty"`). Ajustar su prueba.
- [X] T020 [US1] En `internal/build/lockcmd.go`, imprimir el resumen del contrato §3:
  - la línea de crates (con totales de crates.io y de git);
  - las URL y commits de cada repositorio git;
  - la línea de componentes del toolchain;
  - el diff de crates (reusa el de la fase 013) y de `toolchain_components`.

  Ajustar `lockcmd_test.go`.
- [X] T021 [US1] Agregar los casos de integración:
  - en `internal/repo/level2_test.go`, publicar un paquete con `manager: cargo` y su
    `.orig-vendor.tar.xz`;
  - en `internal/ci`, que la aceptación de la PC lo verifique contra `vendor_sha256`.
- [X] T022 [US1] Correr `go test ./internal/cargolock/ ./internal/supply/ ./internal/build/` y
  `go test -tags integration ./internal/repo/ ./internal/ci/`.

**Checkpoint**: US1 está completa con el resolvedor falso. El camino real se prueba en el e2e
(US4).

---

## Phase 4: User Story 2 - El paquete fuente solo lleva lo que se compila (P1)

**Goal**: el componente lleva solo el cierre de las compilaciones declaradas, con stubs para lo
demás. Los binarios precompilados fallan, salvo que se quiten (`deps.remove`) o se regeneren
(`regenerated`).

**Independent Test**: con el fetcher falso:
- una dependencia que solo es de Windows y otra detrás de una feature desactivada quedan como stubs
  y no van al lockfile;
- un `.dll` en un crate falla, salvo que se quite;
- un `.wasm` en el fuente falla, salvo que se declare en `regenerated`, y en ese caso el contenedor
  lo borra.

### Tests

- [X] T023 [P] [US2] Ampliar `internal/supply/cargo_test.go`. El fetcher falso responde a
  `cargo tree` con las salidas de T002, una por compilación. Casos:
  - unión de dos compilaciones; los crates que no están en el cierre quedan como stubs
    (`Cargo.toml`, `src/lib.rs` vacío y `.cargo-checksum.json` con `files: {}` y el `package` del
    lock) y no van en `Deps`;
  - el número de stubs sale en el resultado;
  - dos corridas con stubs y con `deps.remove` dan el mismo `TreeSHA256`, y los
    `.cargo-checksum.json` reescritos tienen las claves ordenadas (FR-009);
  - un crate de git que no está en el cierre no se clona ni se verifica.
- [X] T024 [US2] Implementar el cierre (D4) en `internal/supply/cargo.go`:
  - por cada compilación, `cargo tree --locked --offline -e normal,build <BuildArgs>
    --config <sustitución> --prefix none -f '{p}'` en el contenedor, sin red, contra el vendor
    completo;
  - los objetivos por defecto son los dos de Linux;
  - la unión se lee con `cargolock.ParseTree`, y lo demás se convierte en stubs.
- [X] T025 [P] [US2] Escribir `internal/supply/prebuilt_test.go`:
  - `FindPrebuilt` detecta ELF, PE, Mach-O, `ar` y wasm por firma, y `.obj` y `.lib` por
    extensión;
  - no marca un `.rs` ni un `.blb` de texto;
  - `ApplyRemove` borra un archivo y un directorio, y quita las entradas de `files` del
    `.cargo-checksum.json`;
  - una ruta que no existe da error.
- [X] T026 [US2] Implementar `internal/supply/prebuilt.go` (data-model §Binarios precompilados) y
  usarlo en `ResolveCargoCrates`:
  - después del cierre, `ApplyRemove(deps.remove)`;
  - después, `FindPrebuilt` sobre los crates del cierre: cualquier hallazgo falla con el mensaje
    del contrato §3;
  - sobre el fuente de upstream, `FindPrebuilt` comparado con `regenerated`: lo que no esté
    declarado falla, y una ruta declarada que no existe también.

  Para la comparación con `regenerated`, un directorio cubre todo lo que hay debajo.
- [X] T027 [P] [US2] En `internal/srcbuild/srcbuild_test.go`, comprobar que `Spec.Regenerated`
  produce un `rm -rf -- <ruta>` por ruta en `buildScript`, después de `dpkg-source -x` y antes de
  `dpkg-buildpackage`, y que sin rutas el script no cambia.
- [X] T028 [US2] Implementar `Spec.Regenerated []string` en `internal/srcbuild/srcbuild.go`. Las
  rutas pasan como argumentos del script, no interpoladas: ya vienen validadas en el manifiesto,
  pero se citan igual. Pasarlas desde `level2.go` y `hosted.go`. Agregar `Removed` y `Regenerated`
  a `DepsReport`, y su línea al resumen de `lock` (contrato §3).
- [X] T029 [US2] Agregar un caso en `internal/build/level2_cargo_test.go` en el que una compilación
  declarada en `builds` y `cargo.mk` generan la variable correcta, y el `debian/rules` sin
  `$(CARGO_BUILD_<NOMBRE>)` no valida (T009).

**Checkpoint**: el paquete fuente de un programa en Rust no lleva código que no se compila ni
binarios sin fuente.

---

## Phase 5: User Story 3 - Licencias de todos los crates (P1)

**Goal**: cada crate del cierre pasa el gate de la fase 009, y `lock` lista las licencias por crate.

**Independent Test**: con el fetcher falso:
- un crate sin LICENSE falla nombrando el crate;
- un crate de git sin LICENSE toma el texto de la raíz de su repositorio;
- el código C de un crate `-sys` pasa por el gate.

### Tests

- [X] T030 [P] [US3] Ampliar `internal/build/depslicense_test.go` con un `vendor/` de cargo:
  - el texto se busca en `vendor/<dir>` (`DepDir`);
  - un crate duplicado (`<n>-<v>`) usa su propio directorio;
  - un crate sin licencia falla con el nombre del crate y la sugerencia `repo_file`;
  - un crate de git sin licencia toma la de la raíz del clon (`GitRoots`);
  - un crate con `build.rs`, un `.c` y `sub/LICENSE` con otra licencia → esa licencia también
    pasa por el gate y aparece en la lista;
  - una excepción con `dependency: <crate>` pasa;
  - una excepción con un crate fuera del cierre → error.

### Implementation

- [X] T031 [US3] En `internal/build/depslicense.go`:
  - para cargo, si el crate es de git y no tiene texto, buscar en la raíz del clon de su commit;
  - si el crate tiene `build.rs` y archivos C o C++, recorrer sus subdirectorios en busca de
    licencias (D10).

  Devolver el mapa licencia → crates, indicando cuándo el texto viene de la raíz del repositorio.
- [X] T032 [US3] En `internal/build/lockcmd.go`, imprimir "licencias de los crates:" agrupadas por
  SPDX (contrato §3), solo con `manager: cargo`.

**Checkpoint**: con US1, US2 y US3 se puede publicar Zellij con licencias verificadas.

---

## Phase 6: User Story 4 - Cualquiera recompila el paquete fuente (P2)

**Goal**: el paquete fuente de un programa en Rust lleva lo necesario, y la guía de recompilación
da el mismo `.deb`.

**Independent Test**: `TestE2ELevel2Rust` sigue la guía desde el `.dsc` publicado y obtiene el
mismo sha256.

### Tests

- [X] T033 [P] [US4] Ampliar la prueba de `toolchainFile` (`internal/build`) y
  `internal/srcpkg/srcpkg_test.go`:
  - con un toolchain de Rust, `debian/upstream/toolchain` tiene `layout: rust-installer`,
    `triple` por arquitectura, una línea `component` por componente y una `regenerated` por ruta
    (contrato §5);
  - con Zig y con Go, el formato no cambia.

### Implementation

- [X] T034 [US4] Ampliar `toolchainFile` en `internal/build/lock2.go` con el formato del contrato
  §5. `layout: rust-installer` se escribe cuando `toolchain.name` es `rust`.
- [X] T035 [US4] Ampliar `testdata/project/docs/recompilar-nivel2.md` según el contrato §6:
  - verificar y desempacar cada `component`;
  - combinar con `cp -a` cuando hay `layout: rust-installer`;
  - borrar las rutas `regenerated` después de `dpkg-source -x`;
  - exportar `CARGO_NET_OFFLINE=true`.

  `TestE2ERebuildToolchain` (Zig) y `TestE2ELevel2Go` deben seguir pasando.
- [X] T036 [US4] Crear el fixture `testdata/fixtures/level2-rust/` (research D11):
  - un workspace `tepache-hello-rust/` con:
    - un binario que use `itoa` 1.0.x de crates.io (MIT OR Apache-2.0, sin dependencias);
      comprobar antes que esa versión no trae binarios;
    - `windows-sys` en `[target.'cfg(windows)'.dependencies]`, que debe quedar como stub;
    - una dependencia opcional detrás de la feature `extra`, que no se activa y debe quedar como
      stub;
    - una dependencia de git: un repositorio bare en `testdata/fixtures/level2-rust/git/`. El e2e lo
      sirve con `git http-backend` detrás de un `httptest`, y el contenedor lo alcanza por la
      puerta de enlace de la red bridge. Si no la alcanza, se monta como `file://` y se documenta
      en el fixture;
    - un `assets/hello.wasm` precompilado, declarado en `regenerated`, que `debian/rules` regenera
      con un script de texto del fuente;
    - un `rust-toolchain.toml` que pide 1.80.0, que se ignora (FR-002);
    - `rust-version`, `Cargo.lock` y LICENSE MIT;
  - el tarball `tepache-hello-rust-1.0.0.tar.gz`;
  - `debian/` con `control` (sin `cargo` ni `rustc` en `Build-Depends`), `rules` con la plantilla
    del contrato §2, `copyright` y `source/format`;
  - el manifiesto `tepache-hello-rust.yaml`:
    - toolchain rust 1.99.1 con la firma GPG de D1;
    - `deps.manager: cargo`, con una compilación declarada sin la feature `extra`;
    - `regenerated: [assets/hello.wasm]`;
    - solo trixie y amd64, con su motivo;
  - `rust-key.asc` y el lockfile, generado con `debfactory lock` contra el upstream real y el
    servidor git de la prueba.
- [X] T037 [US4] Escribir `internal/repotest/level2rust_test.go` (`//go:build e2e`) con
  `TestE2ELevel2Rust`, siguiendo `level2go_test.go`:
  - `lock` y doble compilación con dos `.deb` idénticos;
  - el `.dsc` tiene `.orig-vendor.tar.xz`;
  - el servidor git de prueba se levanta en la propia prueba;
  - el componente no tiene el código de `windows-sys` ni el de la dependencia de `extra` (son
    stubs);
  - el archivo regenerado no es el de upstream;
  - el binario se compiló con 1.99.1 aunque `rust-toolchain.toml` pide 1.80.0 (sección `.comment`
    del binario);
  - seguir la guía da el mismo sha256;
  - lintian e instalación pasan.

**Checkpoint**: la garantía de transparencia (principio VII) cubre Rust.

---

## Phase 7: User Story 5 - Nuevas versiones sin trabajo manual (P2)

**Goal**: subir la versión de un programa en Rust se reduce a `lock` y un PR. Si upstream pide un
Rust más nuevo, el error dice qué hacer.

**Independent Test**: en una prueba de `lock`, el fixture pasa a una versión con un crate nuevo,
uno quitado y un crate de git con otro commit, y el diff muestra los tres cambios.

- [X] T038 [P] [US5] En `internal/build/lockcmd_test.go`, con el fetcher falso:
  - un crate agregado, uno quitado y uno con versión cambiada aparecen en el diff;
  - un crate de git con otro commit sale como cambio (`git:<a>` → `git:<b>`);
  - `vendor_sha256` cambia;
  - un build con el lockfile viejo falla por diferencia de lista.
- [X] T039 [US5] Comprobar que `internal/watch` y el flujo del PR no necesitan nada propio de cargo:
  un manifiesto con `manager: cargo` se propone igual que lazysql. Agregar un caso si hace falta.

---

## Phase 8: Polish & Cross-Cutting

- [X] T040 [P] Agregar `internal/cargolock/` a `build-paths.txt`.
- [X] T041 [P] Actualizar la documentación:
  - `docs/operacion-ci.md`:
    - §9: caché `<caché>/cargo`;
    - §10: apartado "Paquetes de nivel 2 en Rust", con manifiesto, llave de Rust, componentes,
      `deps.builds`, plantilla de `debian/rules` (contrato §2), bibliotecas del sistema en los
      crates `-sys`, `deps.remove`, `regenerated`, licencias de git y del código C, y versión de
      Rust;
  - `CLAUDE.md`: en el mapa del código, `cargolock` junto a `gomod`.
- [X] T042 [P] Agregar a `specs/013-go-source-builds/spec.md` y a `specs/009-hosted-hardened-builds/spec.md`
  una nota en los requisitos de gestores: "ampliado a Rust en specs/014".
- [X] T043 Correr `just check`. Además, revisar que el código nuevo no tenga casos por nombre de
  paquete: `rg -n '"zellij"|"strata"' internal/` no debe dar resultados fuera de las pruebas
  (FR-017).
- [X] T044 Correr `just e2e`, que incluye `TestE2ELevel2Rust`, `TestE2ELevel2Go`,
  `TestE2ERebuildToolchain` y `TestE2ELevel2`. Comprobar SC-007 con
  `go test -tags e2e -run TestE2EGhosttyLocal ./internal/repotest/`: mismo lockfile y mismo sha256
  que antes.
- [ ] T045 Después de integrar, en `packages` (PRs aparte, con confirmación del mantenedor y commits
  firmados):
  - subir `debfactory.version`;
  - abrir el PR de `packages/zellij/` con manifiesto (contrato §1), `rust-key.asc`, `debian/`,
    lockfile, excepciones de licencia y lo que decida el mantenedor sobre la allowlist
    (Unicode-3.0, `Apache-2.0 WITH LLVM-exception`; research D10);
  - comprobar SC-001 a SC-004 en el PR, incluida la reproducibilidad de los plugins.

---

## Dependencies & Execution Order

- **Phase 1 → Phase 2**: T002 alimenta T003, T010, T014 y T023.
- **Phase 2** bloquea todo. Dentro de ella:
  - T003 → T004;
  - T005 → T006;
  - T007 → T008 → T009;
  - T010 → T011 → T012;
  - T013 cierra la fase.
- **US1** depende de la fase 2:
  - T014 → T016 → T017 → T018;
  - T015 → T017;
  - T019, T020 y T021 van después de T017.
- **US2** depende de US1:
  - T023 → T024;
  - T025 → T026;
  - T027 → T028;
  - T029 va después de T018.
- **US3** depende de T017 (`DepDir`) y de T016 (`GitRoots`).
- **US4** depende de US1, US2 y US3, porque el e2e necesita el camino completo. T033 y T034 pueden
  ir antes.
- **US5** depende de T020.
- **Polish** va al final. T045 solo después de integrar el PR de debfactory.

## Parallel Example

```text
# Fase 2, en paralelo:
T003 (cargolock_test.go)  T005 (lock_test.go)  T007 (phase014_test.go)  T010 (toolchain_test.go)
# US1, en paralelo tras la fase 2:
T014 (supply/cargo_test.go)  T015 (build/level2_cargo_test.go)  T019 (report.go)
# US2, en paralelo:
T023 (cierre)  T025 (prebuilt_test.go)  T027 (srcbuild_test.go)
```

## Implementation Strategy

1. **MVP**: fases 1, 2 y 3 (US1). Rust se resuelve, se verifica y se compila con el resolvedor falso,
   sin romper Zig ni Go.
2. **US2 y US3**: con ellas ya se puede publicar Zellij (principios IV y VII).
3. **US4**: el e2e real valida el camino completo con red y la guía para terceros.
4. **US5** y Polish. Todo va en un solo PR en debfactory; después, `packages`.
