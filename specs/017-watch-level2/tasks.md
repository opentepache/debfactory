# Tasks: Detector de versiones para paquetes de nivel 2

## Phase 1: Rust con vendor/ propio (US4)

- [X] T001 [US4] Pruebas en `internal/supply/cargo_test.go` e `internal/build`: componente `cargo-vendor`
- [X] T002 [US4] `CargoResult.Dir`, `depsManager.Dir` y su uso en `internal/build/{deps,cargo,lock2,level2}.go`

## Phase 2: Detector (US1–US3)

- [X] T003 [US3] Etapas `toolchain-version`, `watch-toolchain` y `watch-source` en `internal/report/errors.go`
- [X] T004 [US1] Quitar la omisión y adaptar assets, digests y diferencias del lockfile en `internal/ci/watch.go`
- [X] T005 [US1] Sin auto-merge en nivel 2
- [X] T006 [US2] Dependencias y revisión de `debian/` en el cuerpo del PR
- [X] T007 [US3] Traducir los fallos de nivel 2 en `lockFailed`
- [X] T008 Pruebas en `internal/ci/watch_level2_test.go`

## Phase 3: Entrega

- [X] T011 Dependencias sin archivo de licencia como aviso (FR-007): `internal/build/depslicense.go`, constitución 1.18.0
- [X] T009 [P] `docs/operacion-ci.md` y notas en specs/005 y specs/014
- [ ] T010 SC-001 y SC-002 sobre `packages`; SC-003 con atuin
