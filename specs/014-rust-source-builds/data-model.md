# Data Model: Nivel 2 para programas en Rust

Aquí solo va lo que cambia o se agrega. Lo demás (manifiesto, lockfile, estado del repositorio)
sigue como en las fases 008, 009 y 013.

## Manifiesto (`internal/manifest`, `schema/manifest.v1.schema.json`)

| Campo | Cambio | Regla |
|-------|--------|-------|
| `deps.manager` | enum `zig` \| `go` \| `cargo` | Con `cargo`, `toolchain.name` MUST ser `rust` |
| `deps.builds[]` | nuevo, solo con `cargo` | Lista de compilaciones (D5); sin ella, una implícita llamada `main`: lo que cargo compila por defecto para Linux con las features por defecto |
| `deps.builds[].name` | `^[a-z][a-z0-9-]*$`, único | Da la variable `CARGO_BUILD_<NOMBRE>` (mayúsculas, `-` → `_`) |
| `deps.builds[].targets` | lista de triples `^[a-z0-9_]+(-[a-z0-9_]+){1,3}$` | Vacío = Linux amd64 y arm64. Cada objetivo que no sea de Linux MUST tener un componente `rust-std-<objetivo>` en `toolchain.components` |
| `deps.builds[].packages` | lista `^[A-Za-z0-9_-]+$`, sin repetidos | Vacío = sin `-p`: lo que cargo compila por defecto (el paquete raíz o los `default-members`) |
| `deps.builds[].default_features` | bool, por defecto `true` | |
| `deps.builds[].features` | lista `^[A-Za-z0-9_/+.-]+$`, sin repetidos | |
| `deps.remove[]` | nuevo, solo con `cargo`: `{path, reason}` | `path` = `<directorio del crate>/<ruta>`, archivo o directorio (si termina en `/`), sin `..` ni comodines; `reason` ≥ 10 caracteres. MUST existir en el cierre (D9) |
| `regenerated[]` | nuevo, nivel 2; en esta fase solo con `cargo`: `{path, reason}` | `path` relativo a la raíz del fuente, archivo o directorio (`/` final), sin `..` ni comodines, sin empezar por `debian/` ni `vendor/`; `reason` ≥ 10 caracteres. MUST existir en el tarball |
| `toolchain.components[]` | nuevo: `{url, signature}` | Sin `{{arch}}`; `{{version}}` permitido. Mismo host que `toolchain.url`; `signature` MUST darse si el toolchain tiene `signing.gpg` y se verifica con la misma llave |
| `deps.exclude_paths`, `deps.skip` | sin cambio | Con `cargo` MUST estar vacíos (el cierre ya es el mínimo; para quitar archivos se usa `deps.remove`) |
| `license_exceptions[].dependency` | sin cambio de patrón | Con `cargo`, el nombre del crate; MUST corresponder a un crate del cierre |

## Lockfile (`internal/lock`)

```yaml
toolchain: {amd64: <sha256>, arm64: <sha256>}
toolchain_components:
  https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz: <sha256>
signatures:
  https://static.rust-lang.org/dist/rust-1.99.1-x86_64-unknown-linux-gnu.tar.xz.asc: <sha256>
  https://static.rust-lang.org/dist/rust-1.99.1-aarch64-unknown-linux-gnu.tar.xz.asc: <sha256>
  https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz.asc: <sha256>
deps:
  - name: serde
    version: 1.0.228
    url: https://static.crates.io/crates/serde/serde-1.0.228.crate
    hash: sha256:<checksum de Cargo.lock>
    sha256: <el mismo>
  - name: some-git-crate          # (ejemplo; Zellij no tiene crates de git)
    version: 0.1.0
    url: https://github.com/example/repo#<commit de 40 hex>
    hash: git:<commit de 40 hex>
    sha256: <sha256 del árbol vendorizado>
vendor_sha256: <sha256 de zellij_0.46.1.orig-vendor.tar.xz>
```

| Campo | Regla |
|-------|-------|
| `toolchain_components` | Nuevo, omitempty: URL resuelta → sha256, una entrada por `toolchain.components[]`. Exacto: ni de más ni de menos |
| `Dep.Hash` | Con cargo, `sha256:<64 hex>` (crates.io) o `git:<40 hex>` (git) |
| `Dep.URL` | crates.io: URL del `.crate`; git: `<url del repo>#<commit>` |
| `Dep.SHA256` | crates.io: igual al checksum de `Cargo.lock`; git: sha256 del árbol del crate empaquetado de forma reproducible |
| Orden de `deps` | Si todos los `Hash` empiezan por `sha256:` o `git:`: por `Name` y luego por `Version`, en orden estrictamente creciente. Si no: el orden por `Hash` de siempre (Zig y Go) |
| `vendor_sha256` | Sin cambio: el componente `vendor` sirve a Go y a cargo |

`wellFormed` elige el orden por los prefijos, sin conocer el manifiesto. `lockcmd.diff` reusa el diff
por dependencia de la fase 013 y suma el de `toolchain_components`.

## Gestor de dependencias (`internal/build`)

| Implementación | `Component()` | `DepDir(out, d)` | `BuildEnv()` |
|----------------|---------------|------------------|--------------|
| `zigManager` | `zigdeps` | `<out>/<d.Hash>` | — |
| `goManager` | `vendor` | `<out>/vendor/<d.Name>` | `GOTOOLCHAIN=local`, `GOPROXY=off` |
| `cargoManager` | `vendor` | `<out>/vendor/<directorio que cargo dio al crate>` | `CARGO_NET_OFFLINE=true` |

El directorio de un crate es `<nombre>`, o `<nombre>-<versión>` si hay duplicados (D3). Por eso
`cargoManager` guarda el mapa de crate a directorio que obtiene al resolver, y `DepDir` lo consulta.

Además, `cargoManager`:
- escribe `debian/upstream/cargo.mk` y `debian/upstream/cargo-config.toml` en el árbol del paquete
  fuente (D5), por los extras de `srcpkg.Input`, como ya se hace con la llave del toolchain;
- devuelve, junto con la lista, las raíces de licencia de los repositorios git (D10).

`managerFor` elige `cargoManager` cuando el manifiesto dice `deps.manager: cargo`.

## Crates (`internal/cargolock`, nuevo y puro)

| Tipo o función | Qué es |
|----------------|--------|
| `Package{Name, Version, Source, Checksum}` / `ParseLock(data []byte)` | Los paquetes de `Cargo.lock` (v3 y v4). `Source` vacío significa crate local |
| `Source.Kind()`, `GitURL()`, `GitCommit()` | `registry`, `git` o `local`. Para git, la URL sin `?rev=` y el commit que va tras `#`; si no tiene 40 hex, error |
| `RustVersion(cargoToml []byte) (string, error)` | `rust-version` de `[package]` o de `[workspace.package]`; vacío si no hay |
| `CompareRust(a, b string) int` | `1.95` = `1.95.0` < `1.99.1` < `1.100.0` |
| `Checksum` / `ReadChecksum(path)`, `WriteChecksum(path, c)` | `.cargo-checksum.json`: `files` (ruta → sha256) y `package` |
| `ConfigKeys(data []byte) ([]string, error)` | Claves completas de un `.cargo/config.toml` (`source.crates-io.replace-with`, `env.CC`, `target.x86_64-unknown-linux-gnu.rustflags`…), con sus valores de cadena o de lista, para la regla de research D3 punto 5 |
| `ParseTree(out []byte) ([]PkgID, error)` | Salida de `cargo tree --prefix none -f '{p}'`: nombre, versión y origen, sin duplicados ni marcas `(*)` ni `(proc-macro)` |
| `BuildArgs(b manifest.CargoBuild) []string` | Argumentos de cargo de una compilación (`--target`, `-p`, `--no-default-features`, `--features`), ordenados de forma fija; los usan `cargo tree` y `cargo.mk` |

## Binarios precompilados (`internal/supply/prebuilt.go`, nuevo)

| Función | Qué hace |
|---------|----------|
| `FindPrebuilt(root string) ([]Prebuilt, error)` | Recorre el árbol y devuelve `{Path, Kind}` por cada archivo que sea binario por su firma (ELF, PE, Mach-O, `ar`, wasm) o por su extensión |
| `ApplyRemove(vendor string, remove []manifest.PathReason) error` | Borra las rutas y las quita de `files` en el `.cargo-checksum.json` de su crate |

El fuente de upstream se revisa con `FindPrebuilt`, y lo que encuentra se compara con
`regenerated`. Los crates del cierre se revisan después de `ApplyRemove`.

## Toolchain (`internal/supply/toolchain.go`)

`ExtractToolchain(ctx, tarball, dst, triple string, components []string)`: después de desempacar, si
la raíz tiene `rust-installer-version` y `components`, combina `rustc`, `cargo` y
`rust-std-<triple>` (D2). Luego copia en el árbol cada componente adicional, ya verificado. El
parámetro `triple` es el valor de `toolchain.arch_map` para la arquitectura; Zig y Go lo ignoran.

## Compilación (`internal/srcbuild`)

`Input.Regenerated []string`: rutas que `buildScript` borra con `rm -rf` después de
`dpkg-source -x` y antes de `dpkg-buildpackage -b`. Lo hace en las dos compilaciones y en la guía.

## Informe de cadena de suministro (`internal/supply/report.go`)

| Campo | Cambio |
|-------|--------|
| `DepsReport.Manager` | Admite `cargo` |
| `DepsReport.Git` | Nuevo, omitempty: cuántos crates vienen de git |
| `DepsReport.Removed`, `Regenerated` | Nuevos, omitempty: cuántas rutas se quitaron de los crates y cuántas se regeneraron |

## Archivos que la herramienta genera en el paquete fuente

| Archivo | Contenido |
|---------|-----------|
| `debian/upstream/toolchain` | Lo de la fase 013 (con `gpg_fingerprint`, `gpg_key` y `asc`), más `layout: rust-installer`, el `triple` por arquitectura, los `components` (URL, sha256 y asc) y `regenerated` (rutas) para que la guía los use |
| `debian/upstream/toolchain-key.asc` | La llave de Rust |
| `debian/upstream/cargo.mk` | Una variable `CARGO_BUILD_<NOMBRE> := …` por compilación (D5) |
| `debian/upstream/cargo-config.toml` | La sustitución de fuentes hacia `../vendor` (D5) |
