# Quickstart: validar el nivel 2 en Rust

## Prerrequisitos

- Docker en el host y Go 1.26 para la herramienta (`GOTOOLCHAIN=local`).
- Red solo para los pasos e2e y para un `lock` real. Las pruebas unitarias y de integración no la
  usan.

## 1. Pruebas rápidas (sin red)

```sh
go test ./internal/cargolock/ ./internal/lock/ ./internal/manifest/ ./internal/supply/ \
  ./internal/build/ ./internal/srcbuild/ ./internal/srcpkg/
```

Esperado:
- `internal/cargolock`:
  - lectura de `Cargo.lock` v3 y v4 (crates.io, git y locales);
  - `rust-version` en `[package]` y en `[workspace.package]`, y el orden de versiones de Rust;
  - `.cargo-checksum.json`;
  - salida de `cargo tree`;
  - argumentos de cada compilación.
- `internal/supply`:
  - el instalador de Rust de prueba y un componente adicional se combinan en `bin/` y en
    `lib/rustlib/<triple>` (D2);
  - el resolvedor falso cubre:
    - hash distinto, archivo de git cambiado o de más, y commit corto;
    - unión de los cierres de dos compilaciones, con stubs;
    - binario en un crate, quitado con `deps.remove`;
    - binario en el fuente, declarado en `regenerated`;
    - vendor reproducible (dos corridas dan el mismo sha256).
- `internal/build`:
  - lock y build con `manager: cargo` producen `vendor_sha256`, `toolchain_components`, `cargo.mk` y
    `cargo-config.toml`;
  - las licencias de un crate de git salen de la raíz de su repositorio.
- `internal/srcbuild`: el script de compilación borra las rutas regeneradas antes de
  `dpkg-buildpackage`.
- `internal/manifest` y `internal/lock` cumplen las reglas del [data-model](data-model.md) y los
  errores del [contrato](contracts/level2-rust.md) §1.

## 2. Integración

```sh
go test -tags integration ./internal/repo/ ./internal/ci/
just check
```

Esperado:
- se publica un paquete con `manager: cargo` y su `.orig-vendor.tar.xz`;
- ghostty (Zig) y el fixture de Go siguen igual.

## 3. e2e con el fixture en Rust (con red, ≤ 15 min)

```sh
just e2e
```

`TestE2ELevel2Rust`:
1. Hace `lock` del fixture `tepache-hello-rust` con el toolchain real de Rust. El crate de crates.io
   y el de git quedan verificados.
2. Comprueba que el componente no trae la dependencia que solo es de Windows (es un stub).
3. Comprueba que el archivo precompilado declarado en `regenerated` se borra y se regenera.
4. Compila dos veces en trixie/amd64 y obtiene el mismo sha256.
5. Sigue la guía de recompilación y obtiene el mismo `.deb`.

## 4. Zellij en `packages`

Esto se hace después de integrar la fase y subir `debfactory.version`:

```sh
debfactory lock zellij
debfactory build zellij --arch amd64 --suite trixie
debfactory test zellij --arch amd64
```

Esperado (SC-001 a SC-004):
- `lock` lista 460 crates y 196 stubs, sin `openssl-src`.
- `readelf -d` del binario muestra `libcurl.so.4` y `libsqlite3.so.0`, y lintian no informa de
  bibliotecas embebidas.
- Las dos compilaciones dan el mismo `.deb`, plugins incluidos. Es el primer punto donde se
  comprueba que los plugins WebAssembly son reproducibles (research, Riesgos).
- Antes de eso, el PR de Zellij debe resolver lo de las licencias (research D10):
  - las que están fuera de la allowlist, Unicode-3.0 y `Apache-2.0 WITH LLVM-exception`;
  - los 17 crates sin texto de licencia.
