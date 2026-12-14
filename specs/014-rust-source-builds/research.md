# Research: Nivel 2 para programas en Rust

Decisiones de diseño de la fase 014. Cada una dice qué se eligió, por qué y qué se descartó. Las
referencias `archivo:línea` son del estado de `main` en b526149.

Todo se comprobó el 2026-12-13 en contenedores Debian trixie con el toolchain oficial de Rust 1.99.1
y el fuente real de dos programas:

- **Zellij 0.46.1** (paquete de referencia): `Cargo.lock` v4 con 677 paquetes (656 de crates.io, 21
  locales, ninguno de git), `rust-version = "1.95"`.
- **Strata 1.3.1** (primer candidato, descartado; ver "Strata" al final): 667 paquetes (630 de
  crates.io, 24 de git, 13 locales), `rust-version = "1.99.1"`. Sirvió para comprobar los crates de
  git, los nombres de directorio del vendor y la detección de binarios.

## D1. Toolchain: el instalador de static.rust-lang.org con firma GPG de Rust

**Decisión**: el manifiesto declara el toolchain como hoy (`toolchain:` de las fases 009 y 013), y
suma una lista de componentes adicionales sin arquitectura (la biblioteca estándar de otro
objetivo):

```yaml
toolchain:
  name: rust
  version: 1.99.1
  url: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz
  arch_map: {amd64: x86_64, arm64: aarch64}
  signing:
    gpg:
      fingerprint: 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE
      key_file: rust-key.asc
      file: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz.asc
  components:
    - url: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz
      signature: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz.asc
```

- Comprobado con 1.99.1:
  - El `.sha256` publicado coincide con el archivo x86_64 (`231fcae4…`).
  - El `.asc` lo firma la subllave de firma `C13466B7E169A085188632165CB4A9347B3B09DC` de la llave
    "Rust Language (Tag and Release Signing Key)", cuya primaria es
    `108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE`. `gpgv` da `VALIDSIG` con esa primaria en el campo
    11, que es lo que `verifyGPG` ya acepta (fase 013, D1).
  - `rust-std-1.99.1-wasm32-wasip1.tar.xz` (24 MB) tiene la misma firma, con la misma llave.
  - La llave pública es `https://static.rust-lang.org/rust-key.gpg.ascii`.
- Tamaños del toolchain principal: 210 MB (x86_64) y 188 MB (aarch64). Los sha256 quedan en el
  lockfile en el primer `lock` (los de los componentes, uno por URL), y la caché de descargas los
  reusa.
- `components` sirve a cualquier toolchain, pero hoy solo Rust lo usa. Cada componente MUST estar
  en el mismo host que el toolchain y firmado con la misma llave.

**Alternativas descartadas**:
- *Los componentes sueltos para todo* (`rustc-…`, `cargo-…`, `rust-std-…`, 126 MB): son tres URLs y
  tres firmas por arquitectura para ahorrar 84 MB de descarga cacheada. El instalador completo
  cabe en el modelo de toolchain de hoy.
- *rustup*: es otro binario que bajar y verificar, y su trabajo (elegir y combinar componentes) es
  justo lo que hace D2.
- *Derivar la URL de `deps.builds[].targets`*: es más corto, pero esconde una descarga en una
  convención. Con la URL en el manifiesto, todo lo que se baja está escrito y se revisa en el PR.

## D2. Disposición del toolchain: combinar los componentes del instalador

**Decisión**: los archivos de Rust son instaladores. Cada uno trae `install.sh`, `components`,
`rust-installer-version` y un directorio por componente (`rustc`, `cargo`, `rust-std-<triple>`,
`rust-docs`, `clippy-preview`…). `rustc` busca la biblioteca estándar de cada objetivo en
`<sysroot>/lib/rustlib/<triple>/lib`, con el sysroot en `bin/..`. Por eso no basta con desempacar:
hay que combinar los componentes en un solo árbol.

`supply.ExtractToolchain` (`toolchain.go:73`) aprende un paso más:

1. Desempaca con `--strip-components=1`, como hoy.
2. Si la raíz tiene `rust-installer-version` y `components`, copia el contenido de los directorios
   `rustc`, `cargo` y `rust-std-<triple>` en un árbol nuevo, sin sus `manifest.in`, y deja ese
   árbol como toolchain. `<triple>` sale de `toolchain.arch_map`: `x86_64-unknown-linux-gnu` o
   `aarch64-unknown-linux-gnu`.
3. Por cada componente adicional, verificado: lo desempaca y copia en el árbol el contenido de cada
   directorio que lista su archivo `components` (`rust-std-wasm32-wasip1`).
4. Si falta alguno de los componentes esperados, falla nombrándolo.

El resultado tiene `bin/cargo`, `bin/rustc`, `lib/rustlib/<triple>` y
`lib/rustlib/wasm32-wasip1`. El contenedor ya pone `bin/` en el PATH (fase 013, D2). No se ejecuta
`install.sh` ni nada del archivo: solo se copian árboles.

Comprobado: 592 MB combinados en x86_64, más 60 MB de `wasm32-wasip1`. Con ese árbol compilaron
Strata y Zellij, incluidos los plugins de Zellij.

La guía de recompilación hace lo mismo con `cp -a` cuando el toolchain declara
`layout: rust-installer`.

**Alternativas descartadas**:
- *Ejecutar `install.sh --prefix=…`*: ejecuta un script del archivo para hacer lo mismo que la copia.
- *Un campo para elegir los componentes del instalador*: con un solo formato conocido, basta con
  detectarlo.

## D3. Obtener los crates: `cargo vendor` en un contenedor, más verificación propia

**Decisión**: `debfactory lock` y la preparación de cada build obtienen los crates así.

1. **Contenedor con red.** Es la imagen de resolución de siempre (Debian trixie con
   ca-certificates), con el uid del host y con el fuente y el toolchain montados. Dentro corre
   `cargo vendor --locked <out>/vendor` con `CARGO_HOME=/cache/cargo`, una caché por gestor en
   `<caché>/cargo`.
   - `--locked` hace fallar el comando si el `Cargo.lock` de upstream está incompleto o no
     corresponde a `Cargo.toml`, igual que "go.sum cambió" en la fase 013.
   - Los directorios se nombran como hace cargo por defecto: `vendor/<crate>`, y
     `<crate>-<versión>` solo si hay dos versiones del mismo crate. **No** se usa
     `--versioned-dirs`. Lo comprobé con Strata: un crate de Rune incluye un archivo de otro crate
     de su repositorio con `include_str!("../../rune/src/shaders/clip.wgsl")`, y eso solo resuelve
     si el directorio se llama `rune`.
2. **Verificación de los crates de crates.io**, sin confiar solo en cargo.
   1. Para cada crate del cierre (D4) se toma su `.crate` de `/cache/cargo/registry/cache/…`.
   2. Su sha256 MUST ser igual al `checksum` de su entrada en el `Cargo.lock` de upstream.
      Comprobado con `serde 1.0.229`.
   3. Los archivos de `vendor/<crate>/` MUST ser exactamente los del `.crate`, más
      `.cargo-checksum.json`.
   Un crate con otro hash falla nombrando el crate y los dos valores (`HashMismatchError`).
3. **Verificación de los crates de git.** El `Cargo.lock` los fija como
   `git+<url>?rev=<rev>#<commit de 40 hex>`, sin checksum.
   1. La herramienta baja ella misma ese commit en el contenedor, con
      `git fetch --depth 1 <url> <commit>`, y exige que `git rev-parse HEAD` dé el commit completo
      del lock. También trae los submódulos (`git submodule update --init --recursive --depth 1`),
      en los commits que fija el árbol de ese commit, porque cargo los trae y `cargo vendor` copia
      sus archivos.
   2. Compara cada archivo de `vendor/<crate>/` con el del directorio del crate en ese commit. Todos
      MUST coincidir byte a byte, salvo `Cargo.toml` (que `cargo vendor` normaliza) y
      `.cargo-checksum.json`. Comprobado con los crates de Rune en Strata. Que falten archivos
      excluidos por el paquete (p. ej. `README.md`) se admite.
   3. La URL del repositorio sale en el resumen de `lock` para revisarla en el PR. Solo se usa la
      URL que declara el `Cargo.lock` (FR-005).

   Zellij no tiene crates de git. Este camino se prueba con el fixture del e2e (D11).
4. **Crates locales** (`path = …`; los 21 de Zellij, entre ellos los plugins): vienen del árbol del
   fuente, ya comparado contra el tag. No van al lockfile ni se descargan.
5. **Configuración de cargo del fuente** (FR-005a). Antes de vendorizar, la herramienta lee
   `.cargo/config.toml` y `.cargo/config` de la raíz del fuente, que son los que cargo lee desde
   el directorio de trabajo, y falla si tienen alguna de estas claves:
   - **orígenes**: `source`, `patch`, `paths`, `registry`, `registries`, `net`, `http`,
     `credential-alias` o `unstable`;
   - **`include`**: cargo leería otros archivos de configuración que esta revisión no ve;
   - **herramientas**: `build.rustc`, `build.rustc-wrapper`, `build.rustc-workspace-wrapper`,
     `build.rustdoc`, `target.<x>.linker` o `target.<x>.runner`;
   - **`[env]`** que fije herramientas: `CC*`, `CXX*`, `AR*`, `LD*`, `RUSTC*`, `RUSTDOC*`,
     `*_WRAPPER`, `PKG_CONFIG*` o `CARGO*`;
   - **`rustflags`** (`build.rustflags` o `target.<x>.rustflags`) que cambien el enlazador:
     `linker=`, `linker-flavor=` o `-fuse-ld=` (con `link-arg` o `link-args`).

   El error nombra el archivo y la clave. **No hay excepciones**, por dos motivos:
   - las claves de origen contradirían el principio III (cualquier otro origen MUST hacer fallar);
   - en las de herramientas, el mantenedor decidió no admitir excepciones.

   Si upstream necesita otro enlazador, el paquete no se publica hasta que upstream lo quite, o
   hasta otra fase.

   La revisión se hace sobre el fuente con los parches de `debian/patches` aplicados, como lo
   compila `dpkg-source`. Si la clave no hace falta (Zellij 0.46.1 fija `linker` solo para
   `x86_64-pc-windows-gnu`), el paquete la quita con un parche, que se revisa en el PR. `lock` y el
   job del paquete fuente aplican `series` con `git apply`, que exige el contexto exacto y no
   admite rutas fuera del árbol, antes de revisar la configuración y vendorizar, con cualquier
   gestor. Decisión del mantenedor (2026-12-13), en lugar de ignorar las claves de otros targets.

   Además, `cargo vendor` y `cargo tree` corren con `--config` explícitos que fijan crates.io como
   origen (`cargo tree`, además, sin red). La compilación usa
   `--config debian/upstream/cargo-config.toml`, que tiene precedencia sobre los archivos del
   fuente.

   Así, todo lo que se ejecuta al compilar sale del paquete fuente verificado (fuente, vendor y
   `debian/`), del toolchain verificado o de los paquetes de Debian, sin red. Un build script
   malicioso que esté **en** el fuente o en un crate verificado no se puede detectar así, pero se
   publica y se puede auditar, igual que en Go y Zig.

   *Alternativa descartada*: borrar o ignorar el archivo sin decirlo. Cambiaría el fuente respecto
   del tag y escondería algo que upstream decidió; el parche, en cambio, queda en el paquete fuente
   y se revisa.
6. **`Cargo.lock` ausente**: si el fuente no lo trae, la versión falla. La herramienta no genera un
   lock propio.

**Lo que se baja y no se redistribuye**: `cargo vendor` baja todos los crates del `Cargo.lock` (656
en Zellij), también los de otras plataformas. cargo verifica todos contra el `Cargo.lock`. Los que
quedan fuera del cierre (D4) no entran con su código al paquete fuente, así que no van al lockfile
ni al gate, como en la fase 013.

**Implementación**:
- Un paquete nuevo y puro, `internal/cargolock`, sin red ni contenedores. Lee `Cargo.lock` (formato
  TOML, versiones 3 y 4), `rust-version` y `.cargo-checksum.json`, y compara versiones de Rust.
- El TOML se lee con la biblioteca que ya use el repositorio, o con un lector mínimo limitado a esos
  archivos. Se decide en las tareas, sin agregar dependencias si se puede.
- El resolvedor con contenedor va en `internal/supply/cargo.go`, junto a `gomod.go` y `zigdeps.go`.

**Alternativas descartadas**:
- *Bajar cada `.crate` de static.crates.io y armar `vendor/` sin cargo*: obliga a reimplementar los
  crates de git, los nombres de directorio y `.cargo-checksum.json`. cargo ya lo hace, y su
  resultado se verifica por separado.
- *Hacer el vendor en el host*: mismo motivo que en la fase 013 (aislar la configuración y la
  caché).

## D4. El cierre: cada compilación declarada, unida, y stubs para el resto

**Decisión**: el componente solo lleva con su código los crates que usan las compilaciones
declaradas (FR-006).

1. **Cálculo del cierre**, en el mismo contenedor, sin red y contra el vendor completo. Hay un
   `cargo tree` por cada compilación declarada (D5), y el cierre es la unión:

   ```sh
   cargo tree --locked --offline -e normal,build <objetivos> <paquetes y features> --prefix none -f '{p}'
   ```

   - `-e normal,build` incluye las dependencias normales y las de compilación (build scripts y
     macros, que se ejecutan al compilar). Deja fuera las de desarrollo, que solo usan las pruebas.
   - Objetivos por defecto: `--target x86_64-unknown-linux-gnu --target aarch64-unknown-linux-gnu`.
     Las dos arquitecturas van a la vez porque un mismo paquete fuente sirve para las dos.
   - En Zellij, la compilación `zellij` (Linux, sin `vendored_curl`) da 446 crates externos, y la de
     los plugins (`wasm32-wasip1`) suma 14 que solo usa ella. La unión es de **460 crates de 656**.
     Quedan fuera 196, entre ellos la copia de OpenSSL (`openssl-src`) y los crates de Windows y
     macOS.
   - En Strata, sin features por defecto, quedaban 500 de 654, sin `unrar` ni `unrar_sys`.
2. **Stubs**: cargo resuelve el `Cargo.lock` completo antes de compilar, así que un crate que falta
   del directorio rompe la resolución aunque no se compile. Comprobado con Strata: sin los crates
   descartados, cargo falla ("patch location … does not contain packages matching
   `accesskit_macos`"). Cada crate fuera del cierre se reemplaza por un stub:
   - su `Cargo.toml` (metadatos, sin código), sin las tablas `[[bin]]`, `[[example]]`, `[[test]]` ni
     `[[bench]]`: sin ruta, cargo buscaría sus archivos al cargar el manifiesto y fallaría;
   - un `src/lib.rs` vacío;
   - un `.cargo-checksum.json` con `files: {}` y el `package` del lock.

   Comprobado: con los stubs, cargo resuelve sin red y compila Zellij (con sus plugins) y Strata.
   El vendor de Zellij pasa de 656 crates completos a 383 MB sin comprimir y 32 MB con xz.

   Los stubs y los `.cargo-checksum.json` que reescribe `deps.remove` se escriben de forma
   determinista: JSON con claves ordenadas, sin espacios variables y con permisos fijos. El
   componente se empaqueta con el mismo empaquetador reproducible de la fase 013 (FR-009).
3. **Falla cerrado**: si `debian/rules` compilara algo que el cierre no incluyó (otra feature, otro
   paquete u otro objetivo), el código del crate no está, porque el stub está vacío, y la
   compilación falla. El binario no puede usar nada que no haya pasado por la verificación y por el
   gate.
4. El lockfile lista solo los crates del cierre. `lock` imprime cuántos stubs hay.

**Alternativas descartadas**:
- *Vendor completo*: metería la copia de OpenSSL y binarios de Windows en el paquete fuente de
  Zellij (y el código de UnRAR en el de Strata).
- *`cargo-vendor-filterer`*: hace lo mismo, stubs incluidos, pero es una herramienta de terceros
  que habría que bajar, verificar y fijar. El cálculo con `cargo tree` usa solo el toolchain ya
  verificado.
- *Quitar los crates sin dejar stub y regenerar un `Cargo.lock` propio*: el lock de upstream dejaría
  de ser la referencia de los hashes.

## D5. Las compilaciones, en un solo sitio: el manifiesto

**Decisión**: el manifiesto declara cada invocación de cargo que hace `debian/rules`.

```yaml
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
```

| Campo | Regla |
|-------|-------|
| `name` | `^[a-z][a-z0-9-]*$`, único; da nombre a la variable de `cargo.mk` |
| `targets` | Por defecto, Linux amd64 y arm64. Un objetivo de otra plataforma MUST tener su `rust-std-<objetivo>` en `toolchain.components` |
| `packages` | Paquetes del workspace (`-p`). Por defecto, ninguno: cargo compila lo de siempre (el paquete raíz o los `default-members`) |
| `default_features` | Por defecto `true` |
| `features` | Features que se activan |

Sin `builds`, hay una sola compilación implícita, `main` (`$(CARGO_BUILD_MAIN)`): lo que cargo
compila por defecto para Linux, con sus features por defecto.

- `lock` y la preparación del build usan `builds` para el cierre (D4).
- La herramienta escribe en el paquete fuente `debian/upstream/cargo.mk`, con una variable por
  compilación:

  ```make
  CARGO_BUILD_PLUGINS := --target wasm32-wasip1 -p about -p bars …
  CARGO_BUILD_ZELLIJ := -p zellij --no-default-features --features plugins_from_target,web_server_capability,terminal
  ```

  Las compilaciones para Linux no llevan `--target`: compilan para la arquitectura del contenedor.
- También escribe `debian/upstream/cargo-config.toml`, con la sustitución de fuentes que imprime
  `cargo vendor` (`crates-io`, y cada repositorio git hacia `vendored-sources`) y
  `directory = "../vendor"`.
  - La ruta es relativa porque cargo resuelve las rutas de un archivo `--config` dos niveles por
    encima del archivo (documentación de cargo, "Config-relative paths"): de `debian/upstream/` a
    la raíz del fuente.
- El `debian/rules` de cada paquete hace `include debian/upstream/cargo.mk` y llama a
  `cargo build $(CARGO_BUILD_<NOMBRE>)` con `--config debian/upstream/cargo-config.toml` (contrato
  §2).
  - La validación semántica exige que `debian/rules` tenga la línea `include` y use cada
    `$(CARGO_BUILD_<NOMBRE>)`.
  - Si `debian/rules` compilara otra cosa, el build falla igual (D4, punto 3).

Así las compilaciones viven en el manifiesto y llegan al build sin copiarlas a mano (FR-006,
FR-012). El resto queda en `debian/rules`, como en Go:
- las variables de entorno, como `LIBSQLITE3_SYS_USE_PKG_CONFIG=1`;
- el orden de las compilaciones (primero los plugins);
- la copia de los plugins a su sitio;
- qué binarios se instalan.

**Alternativas descartadas**:
- *Features solo en `debian/rules`*: `lock` tendría que leer un Makefile para calcular el cierre.
- *Un solo juego de features y objetivos para todo el workspace* (primer borrador, con Strata):
  Zellij compila con dos juegos distintos, el binario para Linux y los plugins para WebAssembly.
  Juntarlos agranda el cierre o no cubre lo que se compila.
- *Escribir `.cargo/config.toml` en la raíz del fuente*: pisaría el de upstream si trae uno, y
  `dpkg-source` lo vería como un cambio del fuente.

## D6. Componente y lockfile

**Decisión**:
- El componente se llama `vendor`, como el de Go: `dpkg-source` lo desempaca en `<raíz>/vendor`,
  que es donde apunta `cargo-config.toml`.
  - Reusa `vendor_sha256` en el lockfile y `Entry.Components()` (fase 013, D5), porque un paquete
    tiene un solo gestor.
  - Si el tarball de upstream ya trae `vendor/`, `lock` falla con el mensaje de Go, con el nombre
    del lenguaje cambiado.
- `lock.Dep` para cargo:

  | Campo | crates.io | git |
  |-------|-----------|-----|
  | `Name` | nombre del crate | nombre del crate |
  | `Version` | versión | versión |
  | `URL` | `https://static.crates.io/crates/<n>/<n>-<v>.crate` | `<url del repo>#<commit>` |
  | `Hash` | `sha256:<checksum de Cargo.lock>` | `git:<commit>` |
  | `SHA256` | sha256 del `.crate` (igual al checksum) | sha256 del directorio vendorizado (archivo reproducible del árbol) |

- **Orden**: varios crates de git comparten commit, así que ordenar por `Hash` dejaría de ser
  estricto. Con cargo, `deps` se ordena por `Name` y luego por `Version`; cada par es único en un
  `Cargo.lock`. `wellFormed` elige el orden según el prefijo de `Hash` (`sha256:` o `git:`, orden
  por nombre), sin conocer el manifiesto.
- **Componentes del toolchain**: van en un mapa nuevo, `toolchain_components: {<url>: <sha256>}`;
  sus firmas, en `signatures`, como la del toolchain.
- `lockcmd.diff` reusa `moduleDiff` (fase 013) para los crates agregados, quitados y con versión
  cambiada. Un cambio de commit en un crate de git sale como cambio de versión (`git:<a>` →
  `git:<b>`).

**Alternativa descartada**: un componente `cargo-vendor`. Obligaría a otra ruta en
`cargo-config.toml` y no aporta nada, porque el gestor ya dice qué hay dentro.

## D7. Versión de Rust: `rust-version` del `Cargo.toml` raíz

**Decisión**: antes de resolver, `lock` y el build leen `rust-version` del `Cargo.toml` raíz, en
`[package]` o en `[workspace.package]`. Si es mayor que `toolchain.version`, fallan con:

```
Cargo.toml de zellij 0.47.0 pide Rust 1.100.0; el manifiesto declara 1.99.1 (sube toolchain.version y ejecuta lock)
```

- Si no hay `rust-version`, no se comprueba nada. Si un crate necesita un Rust más nuevo, cargo lo
  dice al compilar y falla.
- El `rust-toolchain.toml` del fuente se ignora: sin rustup no puede cambiar el toolchain (FR-002).
  Zellij fija ahí 1.95.0 y compila con 1.99.1. Si un paquete necesitara la versión exacta, la
  declara en `toolchain.version`.
- Comparación de versiones: `1.95` = `1.95.0` < `1.99.1`.

## D8. Entorno de compilación: en `debian/rules` y, por defensa, en el contenedor

**Decisión**: `debian/rules` (contrato §2) fija lo que hace reproducible el binario, y viaja en el
paquete fuente:

```make
include /usr/share/dpkg/pkg-info.mk
include debian/upstream/cargo.mk
export CARGO_HOME := $(CURDIR)/debian/.cargo-home
export RUSTFLAGS := --remap-path-prefix=$(CURDIR)=/build
```

- La doble compilación usa siempre la misma ruta (`srcbuild.BuildPath`). `--remap-path-prefix`
  quita además esa ruta del binario, para que un tercero que compile en otra ruta obtenga el mismo
  `.deb`. Comprobado en Zellij y en Strata: el binario no tiene rutas de compilación.
- El gestor `cargo` añade `CARGO_NET_OFFLINE=true` al contenedor de compilación
  (`depsManager.BuildEnv`). No cambia el resultado; solo impide bajar algo si un `debian/rules`
  olvida `--offline`. La barrera de fondo sigue siendo la red cortada.
- `override_dh_auto_test:` va vacío, porque las pruebas de upstream necesitan crates de desarrollo
  que no están en el cierre. `override_dh_dwz:` también va vacío, como en Go. Zellij ya trae
  `strip = true` en su perfil de release.
- **Bibliotecas del sistema**: cuando un crate `-sys` permite enlazar la biblioteca de Debian, se
  hace con lo que documenta el crate, y la biblioteca va en `Build-Depends`. Es decisión de cada
  paquete. En Zellij:
  - curl: sin la feature `vendored_curl`, `curl-sys` usa `pkg-config` (`libcurl4-openssl-dev`);
  - SQLite: `LIBSQLITE3_SYS_USE_PKG_CONFIG=1` (`libsqlite3-dev`).

  Resultado comprobado: el binario enlaza `libcurl.so.4` y `libsqlite3.so.0`, y la lista de
  bibliotecas embebidas de lintian no encuentra nada en él.

## D9. Binarios precompilados: en los crates y en el fuente de upstream

**Decisión**: la herramienta busca binarios por su firma (ELF, PE/`MZ`, Mach-O, `ar`, wasm `\0asm`)
y por extensión (`.o`, `.obj`, `.a`, `.lib`, `.so`, `.dll`, `.dylib`, `.exe`, `.wasm`) en dos
sitios, con dos reglas. La extensión solo cuenta si el archivo tiene bytes nulos en sus primeros
512 bytes: un objeto o una biblioteca siempre los tiene, y un texto como `COPYING.LIB` (la LGPL
en `wayland-protocols-plasma`, que trae Zellij) no es un binario.

**1. En los crates del cierre** (FR-010): cada binario hace fallar la versión, nombrando el crate y
el archivo, salvo que el manifiesto lo quite:

```yaml
deps:
  remove:
    - {path: aws-lc-sys/builder/prebuilt-nasm/, reason: Windows NASM objects; Linux builds the assembly sources}
    - {path: libloading/tests/, reason: test fixtures (Windows DLLs); not used by the build}
    - {path: vcpkg/test-data/, reason: test fixtures of vcpkg (Windows); not used by the build}
```

- `path` es `<directorio del crate>/<ruta>`: un archivo, o un directorio si termina en `/`. Sin `..`
  ni comodines. Tiene que existir en el cierre.
- Lo quitado sale del crate y de la lista `files` de su `.cargo-checksum.json`, porque cargo solo
  verifica los archivos listados. Si la compilación lo necesitaba, falla sin red: no se puede quitar
  algo que el binario usa.
- Es un campo nuevo. `exclude_paths` (de Zig) se queda igual: allí son directorios del árbol de
  dependencias sin motivo, y cambiar su forma tocaría el manifiesto de ghostty (FR-016).

Hallazgos:

| Crate y archivos | Qué son | ¿Los usa la compilación para Linux? |
|------------------|---------|-------------------------------------|
| Zellij: `aws-lc-sys/builder/prebuilt-nasm/*.obj` (26) | Ensamblador precompilado para Windows | No: en Linux se compilan los `.S` de texto |
| Zellij y Strata: `libloading/tests/nagisa{32,64}.dll` | DLL de Windows para pruebas | No |
| Zellij: `vcpkg/test-data/**` (341) | Datos de prueba de vcpkg (bibliotecas de Windows) | No |
| Strata: `ring/pregenerated/*-nasm.o`, `*-win32n.o`; `psm/src/arch/wasm32.o`; `rquickjs-sys/…/libc.a`; `system-deps/src/tests/**/*.a` | Objetos de otras plataformas y de pruebas | No |
| Strata: `rune-highlights/vendor/highlights.wasm` | Módulo de npm sin fuente, que su `build.rs` mete en el binario | **Sí**: no se puede quitar. Strata no se puede publicar |

**2. En el fuente de upstream** (FR-010a), solo con `manager: cargo` en esta fase: cada binario del
tarball hace fallar la versión, salvo que el manifiesto lo declare como regenerado:

```yaml
regenerated:
  - path: zellij-utils/assets/plugins/
    reason: prebuilt plugins; debian/rules builds them from default-plugins/ (deps.builds plugins)
```

- El contenedor de compilación borra esas rutas después de `dpkg-source -x` y antes de
  `dpkg-buildpackage -b` (`srcbuild.buildScript`), en las dos compilaciones. La guía de
  recompilación hace lo mismo.
  - Si `debian/rules` no las regenera y la compilación las necesita, falla.
  - Si las regenera, el binario solo lleva lo compilado desde el fuente.
- Comprobado en Zellij: borrando los 13 `.wasm` y compilando los 11 plugins que usa el binario
  (`zellij-utils/src/distribution.rs`), el binario se arma bien. Los plugins regenerados no son
  idénticos byte a byte a los del tarball, lo que confirma que el binario no lleva los de upstream.
  Los dos de prueba (`fixture-*`) no los usa el binario.
- Los archivos siguen en el `.orig.tar.gz`: es el tarball de upstream, comparado contra el tag, y
  no se reempaqueta.
- **Por qué solo con cargo**: la revisión del fuente no se ha probado con ghostty ni con lazysql, y
  FR-016 exige que sus manifiestos no cambien. Extenderla al resto del nivel 2 queda para otra fase.

**Alternativas descartadas**:
- *Aceptar binarios sin declararlos*: un paquete fuente que no contiene el fuente de lo que se
  compila rompe la garantía de que el binario se rehace desde lo publicado (principio VII).
- *Reempaquetar el tarball sin los binarios* (`+ds`, como Debian): rompe la comparación con el
  tarball del tag (fase 008) y agrega otra versión upstream que mantener.
- *Comprobar después de compilar que el archivo cambió*: un plugin reproducible podría salir
  idéntico al de upstream y hacer fallar la versión sin motivo. Borrarlo antes es más simple y
  falla cerrado.

## D10. Licencias: el árbol del crate, la raíz del repositorio git y las excepciones

**Decisión**: `depsLicenses` busca los textos en `depsManager.DepDir(out, d)`, que es
`<out>/vendor/<directorio del crate>`, con las reglas de hoy (raíz y `LICENSES/`) y dos más:

1. **Crates de git**: si el crate no trae texto, se usan los archivos de licencia de la raíz del
   repositorio en el mismo commit, que ya bajó D3. En Strata, 16 crates de Rune estaban en este
   caso.
2. **Código C dentro de un crate** (con `build.rs` y archivos `.c`, `.cc`, `.cpp` o `.h`): el gate
   busca también licencias en sus subdirectorios, para que el código de la biblioteca vendorizada
   pase por el gate (historia 3, escenario 3). En Zellij es el caso de `aws-lc-sys`, que tiene
   AWS-LC con licencias ISC, Apache-2.0, MIT y BSD-3-Clause.

Los crates de crates.io sin texto de licencia siguen la regla de la fase 009: fallan con "sin
archivo de licencia (declara license_exceptions con repo_file)", y el mantenedor agrega el texto en
`packages/<p>/`. No basta el campo `license` de `Cargo.toml`, porque el gate exige un texto
(principio IV, fase 009).

**Lo que tendrá que hacer el PR de Zellij en `packages`** (los datos salen del campo `license` de
los 460 crates):
- **Sin texto de licencia (17 crates)**: `backtrace-ext`, `gl_generator`, `highway`, `include_dir`,
  `include_dir_macros`, `khronos_api`, `prost`, `wasmi`, `wasmi_collections`, `wasmi_core`,
  `wasmi_ir`, `wasmi_wasi`, `wasmparser`, `wast`, `xflags`, `xflags-macros` y `xshell-macros`.
  Cada uno necesita su excepción con el texto.
- **Licencias fuera de la allowlist**: Unicode-3.0 (18 crates de ICU) y
  `Apache-2.0 WITH LLVM-exception` (5 crates de wasmi y wasm-tools, sin otra opción). Las demás
  combinaciones tienen al menos una opción permitida.
- Ampliar la allowlist o declarar excepciones es decisión del mantenedor (principio X) y va en ese
  PR, no en esta fase.

## D11. Pruebas sin servicios reales y e2e con uno pequeño

**Decisión**:
- **Unitarias**:
  - `internal/cargolock`: fixtures en `testdata/cargo/`: un `Cargo.lock` v4 con crates de crates.io,
    de git y locales; un `Cargo.toml` con `rust-version` en `[package]` y otro en
    `[workspace.package]`; y un `.cargo-checksum.json`.
  - `internal/supply/cargo_test.go`: un resolvedor falso que escribe un `vendor/` completo y las
    salidas de `cargo tree`. Comprueba:
    - hash distinto y crate de git con un archivo cambiado;
    - unión de cierres de dos compilaciones y stubs;
    - binario detectado y binario quitado con `deps.remove`;
    - binario en el fuente de upstream y binario regenerado;
    - vendor reproducible.
  - `internal/build`: lock y build con `manager: cargo` y el resolvedor falso; licencias de git
    tomadas de la raíz del repositorio.
  - `supply.ExtractToolchain` con un instalador de Rust mínimo de prueba y un componente adicional
    (D2).
  - `internal/srcbuild`: el script de compilación borra las rutas regeneradas.
- **Integración**, sin red: la publicación y la aceptación de la PC ya cubren el componente `vendor`
  (fase 013); se agrega un caso con `manager: cargo`.
- **e2e**: fixture `testdata/fixtures/level2-rust/tepache-hello-rust`, un workspace mínimo con:
  - `itoa` 1.0.x de crates.io (MIT OR Apache-2.0, sin dependencias, con `LICENSE-MIT` y
    `LICENSE-APACHE`);
  - una dependencia de git servida por la propia prueba: un repositorio bare en `testdata`,
    servido por `git http-backend` detrás de un `httptest` del host y alcanzable desde el
    contenedor por la puerta de enlace de la red bridge. Así el e2e no depende de terceros, salvo
    crates.io y static.rust-lang.org, que son el objeto de la prueba;
  - `windows-sys`, solo para Windows, que queda como stub;
  - una dependencia opcional detrás de la feature `extra`, desactivada, que también queda como
    stub;
  - un `assets/hello.wasm` precompilado, declarado en `regenerated`, que `debian/rules` regenera
    con un script de texto;
  - un `rust-toolchain.toml` que pide 1.80.0 y que se ignora (FR-002).

  Antes de implementar hay que comprobar dos cosas:
  - que la versión elegida de `itoa` no trae binarios;
  - que el contenedor de resolución alcanza la puerta de enlace. Si no, se usa un repositorio bare
    montado con `file://` y se documenta en el fixture.

  Se compila dos veces en trixie/amd64 con el toolchain real, se sigue la guía de recompilación y se
  comparan los sha256, como en `level2-go`. Los plugins WebAssembly no van en el e2e, para no
  descargar otro componente: los cubren las unitarias y el paquete real.

## D12. Procedencia y documentación

- `supply.DepsReport.Manager` admite `cargo`. La página de procedencia muestra "Dependencias
  (cargo): 460 crates verificados".
- `build-paths.txt` suma `internal/cargolock/`.
- `docs/operacion-ci.md` §10 suma un apartado de Rust: manifiesto, `debian/rules`, compilaciones,
  `deps.remove`, `regenerated`, licencias de git y versión de Rust.
- La guía de recompilación (`testdata/project/docs/recompilar-nivel2.md`) aprende tres cosas:
  combinar los componentes del instalador de Rust (D2), borrar las rutas regeneradas (D9) y exportar
  `CARGO_NET_OFFLINE=true`.

## Riesgos

- **Tamaño**: cada versión de Zellij suma unos 112 MB al repositorio: dos `.deb` de unos 24 MB, el
  vendor de 32 MB y el tarball de upstream de 32 MB, que incluye los plugins precompilados. Con
  `keep: 3` son unos 340 MB.
- **Tiempo de compilación**: Zellij tardó 2 min en los plugins y 8,5 min en el binario, con 16
  núcleos. La doble compilación por suite y arquitectura (7 × 2 × 2) puede acercarse a los límites
  de los runners gratuitos. Se mide en la primera versión.
- **Reproducibilidad de los plugins WebAssembly**: no se ha probado todavía que dos compilaciones de
  los plugins den lo mismo. Si no fuera así, la doble compilación lo detecta y la versión no se
  publica. Se comprueba al implementar, con el paquete real.
- **AWS-LC dentro del binario**: es una biblioteca criptográfica que se compila desde el código C de
  su crate. Debian no la tiene como biblioteca, así que no hay alternativa del sistema, y lintian no
  la marca. Las correcciones de seguridad de AWS-LC llegan con versiones nuevas de Zellij, no con
  actualizaciones de Debian.

## Strata: por qué se descartó

Strata 1.3.1 (lgse/strata) fue el primer candidato. Lo que se comprobó con él sigue valiendo para el
diseño:
- compila sin red y sin UnRAR (`--no-default-features`) ni actualizador
  (`STRATA_UPDATER=disabled`);
- tiene crates de git (Rune), y los nombres de directorio del vendor importan.

Se descartó por tres motivos:
1. **Un binario sin fuente**: Rune trae `crates/rune-highlights/vendor/highlights.wasm`, el
   `dist/highlights.wasm` del paquete npm `@pierre/highlights` 0.2.0 (Apache-2.0), sin su código
   fuente. Su `build.rs` lo traduce a Rust y queda dentro del binario. Con D9 la versión falla, y no
   se puede quitar.
2. **Demanda**: el repositorio se creó en agosto de 2026 y tiene unas 1 900 estrellas. Su público
   está sobre todo en Arch (Omarchy), y en Debian y Ubuntu ya publicamos Yazi y superfile.
3. **Costo**: unos 110 MB por versión, unos 12 min por compilación y cinco licencias fuera de la
   allowlist, con versiones casi cada semana.

Se puede volver a evaluar si Rune incluye el fuente de ese módulo o lo genera desde fuente.
