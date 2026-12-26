# Implementation Plan: Detector de versiones para paquetes de nivel 2

**Branch**: `017-watch-level2` | **Date**: 2026-12-26 | **Spec**: [spec.md](spec.md)

## Summary

`build.Env.Lock` ya resuelve el nivel 2, así que el detector solo deja de omitirlo y adapta lo que
suponía un artefacto binario: los assets esperados, la comparación de hashes, los avisos y el texto
del PR. Aparte, en Rust el directorio de los crates verificados pasa a `cargo-vendor/` cuando el
fuente ya usa `vendor/`.

## Technical Context

Go 1.26, sin dependencias nuevas. Código: `internal/ci/watch.go`, `internal/build` (`deps.go`,
`cargo.go`, `lock2.go`, `level2.go`), `internal/supply/cargo.go`, `internal/report/errors.go`.
Pruebas con `httptest` y los fetchers falsos; sin Docker ni red.

## Constitution Check

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | Ninguna lógica por paquete ni campo nuevo en el manifiesto | ✅ |
| II. Dos niveles | El nivel y su justificación no cambian | ✅ |
| III. Cadena de suministro | El lockfile lo genera la misma orden, con toolchain firmado y cada dependencia verificada. Los contenedores no reciben los tokens del job | ✅ |
| IV. Licencias | Enmienda 1.18.0 en este mismo cambio: dependencia sin archivo de licencia = aviso. El gate de dependencias corre al preparar el PR; el auto-merge queda apagado para que una persona revise `debian/copyright` | ✅ |
| V. No duplicar | Sin cambios | ✅ |
| VI. Versionado | `revision: 1` con cada versión nueva, como en nivel 1 | ✅ |
| VII. Reproducible y verificable | Sin `vendor/` propio, el componente es el mismo byte a byte | ✅ |
| VIII. Automatización | Menos trabajo manual; cada fallo dice paquete, etapa y motivo | ✅ |
| IX. Simplicidad operativa | Sin servicios nuevos | ✅ |
| X. La IA propone | Sin cambios | ✅ |

## Decisiones

- **D1. Directorio de los crates.** `CargoResult.Dir` es `vendor` o, si el fuente ya lo tiene,
  `cargo-vendor`. Da nombre al componente (`.orig-<dir>.tar.xz`) y a la ruta de
  `cargo-config.toml`. El hash
  sigue en `vendor_sha256` y `vendor_dir: cargo-vendor` registra el directorio, porque el estado del
  repositorio y la verificación de la PC (`accept`) sacan de ahí el nombre del tarball. *Alternativa
  descartada*: cambiar siempre el nombre, porque alteraría el paquete fuente de zellij.
- **D2. Go no cambia.** Allí `vendor/` solo puede ser la copia de los módulos de `go.mod`
  (specs/013, D4); en Rust es un directorio cualquiera.
- **D3. Etapas.** `toolchain-version` (la versión pide un toolchain más nuevo) se separa de
  `toolchain` (descarga o firma), porque la primera no se arregla reintentando. En las dependencias,
  un hash distinto pasa a la etapa `verify` y un fallo de descarga a `fetch` (se reintenta); lo que
  queda en `deps` se notifica como `watch-source`.
- **D4. Assets.** Solo se exigen en el release si `source.url` apunta a
  `/releases/download/`; el archivo del tag no es un asset.
