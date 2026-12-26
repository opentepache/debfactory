# Contrato: paquete de nivel 2 en Rust

Este contrato describe lo que ve quien mantiene `packages` y lo que recibe un tercero que recompila.
Los mensajes se muestran con su formato exacto; los valores entre `<>` cambian en cada caso.

## 1. Manifiesto (Zellij)

```yaml
schema: 1
name: zellij
version: 0.46.1
revision: 1
level: 2
justification: |
  The official binary embeds curl, OpenSSL and SQLite. Built from source it
  links the system libcurl and libsqlite3, and its WebAssembly plugins are
  built from their sources instead of the prebuilt ones in the tarball.
# … resumen, descripción, licencia, source (tarball del tag), test …
toolchain:
  name: rust
  version: 1.99.1
  url: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz
  arch_map: {amd64: x86_64, arm64: aarch64}
  signing:
    gpg:
      fingerprint: 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE
      key_file: rust-key.asc                       # en packages/zellij/
      file: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz.asc
  components:
    - url: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz
      signature: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz.asc
deps:
  manager: cargo
  builds:
    - name: plugins
      targets: [wasm32-wasip1]
      packages: [about, bars, configuration, context-menu, layout-manager, multiple-select,
                 plugin-manager, prompt, session-manager, share, strider]
    - name: zellij
      packages: [zellij]
      default_features: false
      features: [plugins_from_target, web_server_capability, terminal]
  remove:
    - {path: aws-lc-sys/builder/prebuilt-nasm/, reason: Windows NASM objects; Linux builds the assembly sources}
    - {path: libloading/tests/, reason: test fixtures (Windows DLLs); not used by the build}
    - {path: vcpkg/test-data/, reason: test fixtures of vcpkg (Windows); not used by the build}
regenerated:
  - path: zellij-utils/assets/plugins/
    reason: prebuilt plugins; debian/rules builds them from default-plugins/
license_exceptions:
  - dependency: wasmi
    licenses: [MIT]
    reason: the crate on crates.io ships no license text; the text is in its repository
    repo_file: licenses/wasmi-LICENSE-MIT
```

Errores de validación (`debfactory validate`):

| Caso | Mensaje |
|------|---------|
| `manager: cargo` con otro toolchain | `deps.manager: con manager cargo, toolchain.name debe ser rust (es <nombre>)` |
| `builds` o `remove` sin cargo | `deps.<campo>: solo aplica con manager cargo` |
| `regenerated` sin cargo | `regenerated: en esta fase solo aplica con deps.manager cargo` |
| `skip` o `exclude_paths` con cargo | `deps.<campo>: no aplica con manager cargo (usa deps.remove para quitar archivos)` |
| Nombre de compilación repetido | `deps.builds[<i>].name: <nombre> repetido` |
| Objetivo sin su biblioteca estándar | `deps.builds[<i>].targets: <objetivo> necesita rust-std-<objetivo> en toolchain.components` |
| Componente con `{{arch}}` u otro host | `toolchain.components[<i>].url: <motivo>` |
| Ruta inválida | `deps.remove[<i>].path` o `regenerated[<i>].path`: `ruta inválida <ruta>` |
| `debian/rules` sin el include, sin una compilación o sin `dh_clean -Xvendor/` | `debian/rules: con manager cargo, debe incluir debian/upstream/cargo.mk, usar $(CARGO_BUILD_<NOMBRE>) y --config debian/upstream/cargo-config.toml, y proteger vendor/ con dh_clean -Xvendor/ (falta: <lista>)` |

## 2. `debian/rules` (Zellij)

```make
#!/usr/bin/make -f
include /usr/share/dpkg/pkg-info.mk
include debian/upstream/cargo.mk

export CARGO_HOME := $(CURDIR)/debian/.cargo-home
export RUSTFLAGS := --remap-path-prefix=$(CURDIR)=/build
# SQLite del sistema (curl del sistema: sin la feature vendored_curl).
export LIBSQLITE3_SYS_USE_PKG_CONFIG := 1

CARGO := cargo build --frozen --offline --release \
  --config debian/upstream/cargo-config.toml --target-dir _build
PLUGINS := about bars configuration context-menu layout-manager multiple-select \
  plugin-manager prompt session-manager share strider

%:
	dh $@

override_dh_auto_build:
	$(CARGO) $(CARGO_BUILD_PLUGINS)
	mkdir -p zellij-utils/assets/plugins
	for p in $(PLUGINS); do \
	  cp _build/wasm32-wasip1/release/$$p.wasm zellij-utils/assets/plugins/; done
	$(CARGO) $(CARGO_BUILD_ZELLIJ)

override_dh_auto_install:
	install -D -m 0755 _build/release/zellij debian/zellij/usr/bin/zellij

override_dh_auto_test:
override_dh_dwz:

override_dh_auto_clean:
	rm -rf debian/.cargo-home _build

# dh_clean borra los *.orig del árbol; cargo vendor deja un Cargo.toml.orig en
# cada crate y su .cargo-checksum.json lo exige.
override_dh_clean:
	dh_clean -Xvendor/
```

- `cargo` y `rustc` no van en `Build-Depends`: los pone en el PATH el toolchain verificado.
- Sí van las bibliotecas que piden los crates `-sys`. Para Zellij son `pkg-config`,
  `libcurl4-openssl-dev`, `libssl-dev` (la pide `openssl-sys` para curl) y `libsqlite3-dev`.
- `debian/copyright` lleva `Files: vendor/*` con las licencias que lista `lock` (§3), incluidos los
  textos de los crates de git y de las excepciones.
- Un programa sin crates externos no declara `deps`, así que no tiene `cargo.mk` ni
  `cargo-config.toml`. `--frozen --offline` sigue manteniendo la compilación sin descargas.

## 3. `debfactory lock zellij`

Al terminar, además del diff de siempre, imprime:

```text
toolchain rust 1.99.1: amd64 <sha256>… (firma gpg ok), arm64 <sha256>… (firma gpg ok)
componentes del toolchain: rust-std-1.99.1-wasm32-wasip1 <sha256>… (firma gpg ok)
crates: 460 verificados contra Cargo.lock (460 de crates.io, 0 de git), 196 fuera del cierre como stubs (vendor <sha256>…)
compilaciones: plugins (wasm32-wasip1, 11 paquetes), zellij (linux, 1 paquete, sin features por defecto)
quitados de los crates (deps.remove): 369 archivos en 3 rutas
regenerados del fuente (regenerated): 13 archivos en 1 ruta
licencias de los crates:
  MIT OR Apache-2.0: …
  …
```

Fallos: el comando sale con error y el mensaje nombra el dato.

| Caso | Mensaje |
|------|---------|
| Rust más nuevo que el declarado | `Cargo.toml de zellij <versión> pide Rust <x>; el manifiesto declara <y> (sube toolchain.version y ejecuta lock)` |
| `Cargo.lock` incompleto | `Cargo.lock de zellij <versión> no corresponde a Cargo.toml (cargo --locked falló): <salida de cargo>` |
| Hash distinto (crates.io) | `crate <n> <v>: Cargo.lock dice <sha256>, el .crate da <sha256>` |
| Archivo distinto (git) | `crate <n> <v> (git <commit>): <ruta> no coincide con el commit` |
| Archivo de más (git) | `crate <n> <v> (git <commit>): <ruta> no está en el commit` |
| Commit corto | `crate <n> <v>: el origen git <origen> no fija un commit completo` |
| Binario en un crate | `crate <n> <v>: <ruta> es un binario precompilado (<tipo>); quítalo en deps.remove si el build no lo usa` |
| Binario en el fuente | `el fuente de zellij <versión> trae un binario precompilado: <ruta> (<tipo>); decláralo en regenerated si debian/rules lo regenera` |
| Ruta que no existe | `deps.remove[<i>]: <ruta> no está en el cierre` / `regenerated[<i>]: <ruta> no está en el fuente` |
| Configuración de cargo del fuente | `el fuente de zellij <versión> trae <archivo> con <clave>; no se admite (cambia orígenes o herramientas de cargo)` |
| Fuente sin `Cargo.lock` | `el fuente de zellij <versión> no trae Cargo.lock` |
| Upstream ya trae `vendor/` y `cargo-vendor/` (con solo `vendor/`, los crates van en `cargo-vendor/`; specs/017) | `el fuente de zellij <versión> ya trae vendor/ y cargo-vendor/; no queda directorio para los crates` |
| Sin crates externos | `<p> <v>: no hay crates externos que vendorizar; quita deps del manifiesto` |
| Licencia | Los mensajes del gate de la fase 009, con el nombre del crate como dependencia |

## 4. Compilación

- El contenedor tiene `/opt/toolchain/bin` en el PATH y `CARGO_NET_OFFLINE=true` en el entorno. La
  red se corta antes de `dpkg-buildpackage`, como en todo nivel 2.
- Después de `dpkg-source -x` se borran las rutas de `regenerated`. Si `debian/rules` no las
  regenera y la compilación las necesita, falla.
- Un crate fuera del cierre es un stub vacío. Si `debian/rules` compilara otra cosa, la compilación
  falla.
- El paquete fuente contiene `zellij_0.46.1.orig.tar.gz`, `zellij_0.46.1.orig-vendor.tar.xz` y
  `zellij_0.46.1-0~tepache1+deb13.debian.tar.xz` (versión con el sufijo de la suite). El estado del repositorio registra el componente `vendor` con su
  sha256, y la PC lo compara con `vendor_sha256` antes de firmar.

## 5. `debian/upstream/toolchain`

```text
name: rust
version: 1.99.1
layout: rust-installer
gpg_fingerprint: 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE
gpg_key: debian/upstream/toolchain-key.asc
amd64: {url: https://static.rust-lang.org/dist/rust-1.99.1-x86_64-unknown-linux-gnu.tar.xz, sha256: <sha256>, asc: <url>.asc, triple: x86_64-unknown-linux-gnu}
arm64: {url: https://static.rust-lang.org/dist/rust-1.99.1-aarch64-unknown-linux-gnu.tar.xz, sha256: <sha256>, asc: <url>.asc, triple: aarch64-unknown-linux-gnu}
component: {url: https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz, sha256: <sha256>, asc: <url>.asc}
regenerated: zellij-utils/assets/plugins/
```

`layout`, `triple` y `component` aparecen solo con el instalador de Rust. `regenerated` aparece solo
si el manifiesto lo declara. Hay una línea `component` por cada componente y una línea `regenerated`
por cada ruta.

## 6. Guía de recompilación

El paso `debfactory:toolchain` de la fase 013 se amplía sin cambiar lo que hace con Zig y Go:

1. Baja el toolchain, comprueba su sha256 y verifica la firma GPG, como con Go. Hace lo mismo con
   cada `component`.
2. Desempaca cada archivo con `tar -xf` en un directorio temporal.
3. Con `layout: rust-installer`, copia con `cp -a` en `/opt/toolchain` el contenido de `rustc`,
   `cargo` y `rust-std-<triple>`, y el de cada directorio que lista el archivo `components` de cada
   componente adicional. Sin `layout`, desempaca en `/opt/toolchain` como hoy.
4. Enlaza en `/usr/local/bin` los ejecutables de `/opt/toolchain/*` y de `/opt/toolchain/bin/*`.

El paso de compilación:
- borra con `rm -rf` cada ruta `regenerated` después de `dpkg-source -x`;
- exporta `CARGO_NET_OFFLINE=true`, que no afecta a los paquetes que no son de Rust;
- corta la red, como hoy.

## 7. Procedencia publicada

```json
{"toolchain": {"name": "rust", "version": "1.99.1", "ok": true},
 "deps": {"manager": "cargo", "count": 460, "removed": 3, "regenerated": 1, "skipped": 0, "ok": true}}
```
