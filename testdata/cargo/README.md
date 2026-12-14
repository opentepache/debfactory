# Fixtures de cargo (specs/014)

Archivos de texto escritos a mano para `internal/cargolock` y `internal/supply`:

- `Cargo.lock` (v4) y `Cargo.v3.lock`: crates de crates.io (uno en dos versiones), uno de git y uno
  local. Los checksums son de prueba, salvo el de `itoa` 1.0.11.
- `Cargo.package.toml`, `Cargo.workspace.toml`, `Cargo.none.toml`: `rust-version` en `[package]`,
  heredado de `[workspace.package]` y ausente.
- `cargo-checksum.json`: un `.cargo-checksum.json` de crate.
- `tree.txt`: salida de `cargo tree --prefix none -f '{p}'` con duplicados y marcas.
- `config.toml`: un `.cargo/config.toml` con todas las claves que la regla de research D3 punto 5
  rechaza, y otras que admite.

Los instaladores de Rust de prueba (D2) no son fixtures: las pruebas los generan con
`testutil`/`tar` en un directorio temporal, para no guardar binarios en el repositorio.
