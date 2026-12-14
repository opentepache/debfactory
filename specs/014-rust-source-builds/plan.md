# Implementation Plan: Nivel 2 para programas en Rust

**Branch**: `014-rust-source-builds` | **Date**: 2026-12-13 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/014-rust-source-builds/spec.md`

## Summary

El nivel 2 suma un tercer gestor de dependencias, `cargo`, con el mismo esquema que Zig y Go:
toolchain verificado, dependencias verificadas en un componente del paquete fuente, gate de
licencias por dependencia y compilación sin red. El paquete de referencia es **Zellij 0.46.1**,
compilado contra curl y SQLite del sistema y con sus plugins WebAssembly compilados desde el fuente.
Strata fue el primer candidato y quedó descartado; el motivo está en el research.

1. **Toolchain**: se usa el instalador de static.rust-lang.org, con su sha256 en el lockfile y su
   firma `.asc` verificada con la llave de Rust (D1).
   - Hay componentes adicionales firmados, como `rust-std-wasm32-wasip1`, para otros objetivos.
   - La herramienta combina `rustc`, `cargo` y las bibliotecas estándar en un solo árbol (D2).
2. **Crates**: `cargo vendor --locked` corre en un contenedor aislado (D3). Después, la herramienta
   verifica por su cuenta:
   - cada `.crate` contra el checksum de `Cargo.lock`;
   - cada crate de git contra su commit, archivo por archivo.
3. **Cierre**: cada compilación declarada calcula su cierre con `cargo tree`, para Linux amd64 y
   arm64 o para el objetivo que declare. El componente es la unión de esos cierres, y lo demás se
   reemplaza por stubs sin código (D4).
   - En Zellij entran 460 de los 656 crates.
   - Quedan fuera la copia de OpenSSL y los crates de Windows y macOS.
   - El vendor ocupa 32 MB con xz.
4. **Compilaciones en un solo sitio**: el manifiesto las declara en `deps.builds`, con objetivos,
   paquetes y features. La herramienta escribe `debian/upstream/cargo.mk` y `cargo-config.toml`
   para que `debian/rules` los use (D5).
5. **Componente y entorno**:
   - El componente se llama `vendor`, como el de Go, con `vendor_sha256` y las dependencias
     ordenadas por nombre (D6).
   - La versión de Rust la manda `rust-version` (D7).
   - El entorno reproducible va en `debian/rules`, y `CARGO_NET_OFFLINE` se fija también por
     defensa (D8).
6. **Binarios precompilados** (D9):
   - Los que aparecen en los crates fallan, salvo que se quiten con su motivo (`deps.remove`).
   - Los que trae el fuente de upstream fallan, salvo que se declaren como regenerados
     (`regenerated`). En ese caso se borran antes de compilar.
7. **Licencias**: se buscan en el árbol del crate, en la raíz del repositorio git para los crates de
   git, y en los subdirectorios cuando el crate trae código C (D10).
8. **Pruebas y documentación**: unitarias con fixtures, un e2e con un fixture mínimo en Rust, y la
   guía de recompilación (D11, D12).

Se hace en un PR en debfactory. Después, en `packages`, van el PR que sube `debfactory.version` y el
de Zellij. Este último lleva sus excepciones de licencia y lo que decida quien mantiene `packages`
sobre la allowlist.

**Comprobado con el fuente real** (Zellij 0.46.1 y Rust 1.99.1 en contenedores trixie, 2026-12-13):
- la firma del toolchain y de `rust-std-wasm32-wasip1`, y la combinación de los componentes;
- el vendor, la unión de los cierres de las dos compilaciones y los stubs;
- la compilación sin red de los 11 plugins desde el fuente y del binario sin `vendored_curl`, con
  `LIBSQLITE3_SYS_USE_PKG_CONFIG=1`.

El binario resultante:
- enlaza `libcurl.so.4` y `libsqlite3.so.0`;
- no tiene copias embebidas que detecte lintian;
- no lleva rutas de compilación.

Con Strata 1.3.1 se comprobaron los crates de git, la importancia de los nombres de directorio del
vendor y el caso de un binario sin fuente que bloquea la publicación.

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`) para la herramienta. Los paquetes se compilan
con el Rust que declara cada manifiesto (para Zellij, 1.99.1).

**Primary Dependencies**: las de hoy. `Cargo.lock`, `rust-version` y `.cargo-checksum.json` se leen
en `internal/cargolock`. Las herramientas externas ya se usan: Docker, `gpgv`, `xz` y `git` (dentro
del contenedor de resolución).

**Storage**:
- Caché de cargo en `<caché>/cargo` (registro, `.crate` y repositorios git), montada en el
  contenedor de resolución.
- Lockfile con `vendor_sha256`, `toolchain_components` y `deps[]` con hashes `sha256:` o `git:`.
- El formato del estado del repositorio no cambia.

**Testing**:
- `go test` de `internal/cargolock`, `lock`, `manifest`, `supply`, `build`, `srcbuild` y `srcpkg`,
  con fixtures y un resolvedor falso.
- `-tags integration` de `repo` y `ci`.
- `-tags e2e` con `TestE2ELevel2Rust`, que entra en `just e2e` por el patrón `Level2`.

**Target Platform**: el runner del PR, la compilación hospedada (fase 009) y la PC de publicación;
arquitecturas amd64 y arm64. Los plugins WebAssembly son un objetivo de compilación, no una
arquitectura publicada.

**Project Type**: CLI (`debfactory lock`, `build`, `ci`).

**Performance Goals**:
- `lock` de Zellij en menos de 10 min con la caché fría. Son 656 crates; el vendor completo tardó
  unos 2 min.
- La preparación de cada build reusa la caché de cargo.
- El e2e nuevo cabe en el presupuesto de `just e2e` (≤ 15 min por fixture).

**Constraints**:
- Las pruebas no llaman a servicios reales; solo el e2e usa red.
- El lockfile y el `.deb` de ghostty y de lazysql no cambian (FR-016, SC-007).
- Todo falla cerrado: hash, commit, versión de Rust, licencias, binarios precompilados y red.

**Scale/Scope**:
- un paquete nuevo, `internal/cargolock` (unas 350 líneas);
- un resolvedor, `internal/supply/cargo.go` (unas 400 líneas, con cierre, stubs y verificación de
  git);
- la detección de binarios, `prebuilt.go`;
- `cargoManager`, la combinación del toolchain con componentes y el borrado de lo regenerado;
- el esquema, la guía y la documentación.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | Zellij se declara con manifiesto, lockfile y `debian/`. Las compilaciones viven en el manifiesto y llegan al build por archivos generados (D5). No hay casos especiales por paquete (FR-012, FR-017) | ✅ |
| II. Dos niveles | El mantenedor elige el nivel 2 con `justification` (constitución 1.17.0): el binario oficial embebe curl, OpenSSL y SQLite | ✅ |
| III. Cadena de suministro | El toolchain y sus componentes tienen sha256 fijado y firma GPG de Rust (D1). Cada `.crate` se verifica contra `Cargo.lock`, por cargo y por la herramienta. Cada crate de git se verifica contra su commit completo, solo desde la URL del lock (D3). La configuración de cargo del fuente no puede cambiar orígenes ni herramientas, y no admite excepciones (D3 punto 5). El lockfile solo cambia con `lock`. Lo que se baja y no entra al cierre no se redistribuye (D4) | ✅ |
| IV. Licencias | Cada crate del cierre pasa el gate de la fase 009, incluido el código C de los crates `-sys` (D10). Las licencias fuera de la allowlist las decide quien mantiene `packages`, en el PR de Zellij (principio X) | ✅ |
| V. No duplicar | Zellij no está en Debian ni en Ubuntu, y upstream no publica un repositorio APT | ✅ |
| VI. Versionado | Sin cambios: `<upstream>-0~tepache<N>+<sufijo de la suite>` (nivel 2) | ✅ |
| VII. Reproducible y verificable | El componente es reproducible, y la doble compilación usa ruta fija y `--remap-path-prefix`. La guía para terceros combina el instalador y borra lo regenerado (D2, D8, D12). Ningún binario precompilado llega al paquete fuente desde los crates ni al binario desde el fuente de upstream (D9). El código C que traen los crates `-sys` (p. ej. AWS-LC en Zellij) se compila desde el fuente que está en el componente y pasa por el gate de licencias. No es una copia binaria, y lintian no la marca. Cuando Debian tiene la biblioteca, se enlaza la del sistema (D8) | ✅ |
| VIII. Automatización | Una versión nueva se prepara con `lock` y un PR. Si `rust-version` pide un Rust más nuevo, el error dice qué hacer (D7) | ✅ |
| IX. Simplicidad operativa | No hay servicios nuevos ni herramientas de terceros (`cargo-vendor-filterer` se descartó, D4). La imagen de resolución es la de siempre | ✅ |
| X. La IA propone | Esta fase no toca la allowlist. Las licencias de Zellij las decide quien mantiene `packages` | ✅ |

**Flujo y quality gates**: los siete gates aplican igual. La resolución de crates, el cierre, la
detección de binarios y el gate de licencias de las dependencias corren donde ya corren los de Zig y
Go: en `lock` y en la preparación de cada build, antes de compilar.

**Post-diseño**: no hay violaciones y Complexity Tracking queda vacío. La revisión de binarios en el
fuente de upstream (D9.2) es nueva para el nivel 2, pero en esta fase solo aplica con `cargo`, así
que ghostty y lazysql no cambian.

## Project Structure

### Documentation (this feature)

```text
specs/014-rust-source-builds/
├── plan.md              # este archivo
├── research.md          # D1–D12, riesgos y por qué se descartó Strata
├── data-model.md        # manifiesto, lockfile, cargoManager, internal/cargolock, binarios
├── quickstart.md        # validación local, e2e y en packages
├── contracts/
│   └── level2-rust.md   # manifiesto y debian/rules de Zellij, mensajes de lock, toolchain y guía
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code

```text
internal/cargolock/             # nuevo y puro: Cargo.lock, rust-version, .cargo-checksum.json, cargo tree, argumentos (D3–D5, D7)
internal/supply/
├── cargo.go                    # nuevo: vendor en contenedor, verificación de crates.io y git, cierres, stubs
├── prebuilt.go                 # nuevo: detección de binarios, deps.remove, comprobación de regenerated (D9)
├── toolchain.go                # ExtractToolchain combina el instalador y los componentes (D2)
└── report.go                   # DepsReport.Manager cargo, Git, Removed, Regenerated
internal/build/
├── deps.go                     # cargoManager; managerFor con cargo
├── lock2.go                    # componentes del toolchain y resumen de lock para cargo
├── level2.go, hosted.go        # extras cargo.mk y cargo-config.toml; rutas regeneradas al contenedor
├── depslicense.go              # raíz del repositorio git y subdirectorios con código C (D10)
└── lockcmd.go                  # diff de crates (reusa el de módulos) y de los componentes del toolchain
internal/lock/lock.go           # toolchain_components; orden por nombre con sha256:/git:
internal/manifest/              # types.go, semantic.go: cargo, builds, remove, regenerated, toolchain.components, debian/rules
schema/manifest.v1.schema.json  # lo mismo en el esquema
internal/srcpkg/srcpkg.go       # debian/upstream/toolchain con layout, triple, component y regenerated
internal/srcbuild/srcbuild.go   # borra las rutas regeneradas; entorno del gestor (CARGO_NET_OFFLINE)
testdata/cargo/                 # fixtures de Cargo.lock, Cargo.toml, .cargo-checksum.json, instalador y componente mínimos
testdata/fixtures/level2-rust/  # tepache-hello-rust (e2e)
testdata/project/docs/recompilar-nivel2.md   # toolchain rust-installer, componentes y rutas regeneradas
internal/repotest/level2rust_test.go         # TestE2ELevel2Rust
build-paths.txt                 # + internal/cargolock/
docs/operacion-ci.md            # §10: apartado de Rust
```

En `packages`, en PRs aparte y después de integrar: `debfactory.version` y `packages/zellij/`, con
su llave de Rust, sus excepciones de licencia y `debian/`.

**Structure Decision**: se sigue la estructura de la fase 013.
- El formato de cargo, que no toca red ni contenedores, va en su propio paquete
  (`internal/cargolock`), como `internal/gomod` y `internal/zon`.
- El resolvedor con contenedor y la detección de binarios van en `supply`.
- La elección del gestor va en `build`.

## Complexity Tracking

Sin violaciones que justificar.
