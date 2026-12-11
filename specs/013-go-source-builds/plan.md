# Implementation Plan: Nivel 2 para programas en Go

**Branch**: `013-go-source-builds` | **Date**: 2026-12-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/013-go-source-builds/spec.md`

## Summary

El nivel 2 aprende un segundo gestor de dependencias, `go`, con el mismo esquema que Zig:
toolchain verificado, dependencias verificadas en un componente del paquete fuente, gate de
licencias por dependencia y compilación sin red.

1. **Toolchain**: el oficial de `dl.google.com`, con sha256 en el lockfile y firma `.asc`
   verificada con la llave de Google, que ya admite el verificador GPG de hoy (D1). El
   contenedor pone `bin/` en el PATH (D2).
2. **Módulos**: `go mod vendor` en un contenedor aislado (`GOTOOLCHAIN=local`, proxy y base de
   checksums oficiales). Después la herramienta recalcula el `h1:` de cada módulo y lo compara
   con el `go.sum` de upstream (D3). El `vendor/` resultante es el componente
   `.orig-vendor.tar.xz`, que `dpkg-source` deja donde `go build -mod=vendor` lo busca (D4).
3. **Generalización**: una interfaz `depsManager` sustituye las suposiciones de Zig repartidas
   en lock, build, hospedado, repo y aceptación de la PC (D6). El lockfile gana `vendor_sha256`
   y `Dep.Version`, sin tocar el formato de ghostty (D5).
4. **Reglas**:
   - La línea `go` de `go.mod` no puede pedir más que el toolchain declarado (D7).
   - Las opciones reproducibles van en `debian/rules`, más `GOTOOLCHAIN=local` y `GOPROXY=off`
     en el contenedor por defensa (D8).
   - Las licencias se buscan en `vendor/<módulo>` (D9).
5. **Pruebas y documentación**: unitarias con fixtures, e2e con un fixture mínimo en Go y la guía
   de recompilación con firma GPG (D10, D11).

Un PR en debfactory. Después, en `packages`, el PR que sube `debfactory.version` y el de lazysql.

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`) para la herramienta. Los paquetes se
compilan con el Go que declara cada manifiesto (lazysql: 1.27.5).

**Primary Dependencies**: las de hoy. El `h1:`, `go.sum`, `modules.txt` y el escape de rutas se
implementan en `internal/gomod`, sin `golang.org/x/mod` (D3). Herramientas externas que ya se
usan: Docker, `gpgv`, `xz`.

**Storage**:
- Caché de módulos por gestor en `<caché>/gomod` (montada en el contenedor de resolución).
- Lockfile con `vendor_sha256` y `deps[].version`.
- Estado del repositorio con el componente `vendor`, sin cambio de formato.

**Testing**:
- `go test` de `internal/gomod`, `lock`, `manifest`, `supply` y `build`, con fixtures y
  resolvedor falso.
- `-tags integration` de `repo` y `ci` (componente `vendor` y aceptación de la PC).
- `-tags e2e` con `TestE2ELevel2Go`, que entra en `just e2e` por el patrón `Level2`.

**Target Platform**: el runner del PR, la compilación hospedada (fase 009) y la PC de
publicación. Arquitecturas amd64 y arm64.

**Project Type**: CLI (`debfactory lock`, `build`, `ci`).

**Performance Goals**:
- `lock` de lazysql en < 3 min con caché fría: unos 66 módulos.
- La preparación de cada build reusa la caché de módulos.
- El e2e nuevo cabe en el presupuesto de `just e2e` (≤ 15 min por fixture, como `level2-zig`).

**Constraints**:
- Las pruebas no llaman a servicios reales; solo el e2e usa red.
- El lockfile y el `.deb` de ghostty no cambian (FR-013, SC-006).
- Falla cerrado en hash, versión de Go, licencias y red.

**Scale/Scope**: un paquete nuevo (`internal/gomod`, ~250 líneas), un resolvedor
(`internal/supply/gomod.go`, ~200 líneas), la interfaz y los cinco sitios con "zigdeps", el
esquema, la guía y la documentación.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | lazysql se declara con manifiesto, lockfile y `debian/`; la herramienta elige el gestor por `deps.manager`, sin casos por paquete (FR-009, FR-014) | ✅ |
| II. Dos niveles | Nivel 2 elegido por el mantenedor con `justification` (constitución 1.17.0); la fase solo agrega un lenguaje | ✅ |
| III. Cadena de suministro | Toolchain con sha256 fijado y firma GPG de Google (D1). Cada módulo, verificado por `go` contra `go.sum` y la base de checksums y, además, por la herramienta con su propio `h1:` (D3). Tarball contra tag, como todo nivel 2. Lockfile solo con `lock` explícito. Los `go.mod` del grafo que no se redistribuyen los verifica `go` contra `go.sum` (D3) | ✅ |
| IV. Licencias | Cada módulo del componente pasa el gate de la fase 009; las excepciones nombran el módulo y MUST corresponder a uno resuelto (D9). Lo que `go` baja para resolver el grafo y no entra al componente no se redistribuye (D3) | ✅ |
| V. No duplicar | lazysql no está en Debian ni en Ubuntu (comprobado en la sesión de evaluación) | ✅ |
| VI. Versionado | Sin cambios: `<upstream>-<revisión>` | ✅ |
| VII. Reproducible y verificable | Componente `vendor` reproducible. Doble compilación idéntica con `-trimpath` y toolchain fijo. Guía de terceros con firma GPG y `bin/` (D8, D11), probada en el e2e | ✅ |
| VIII. Automatización | Una versión nueva se prepara con `lock` y un PR; un Go más nuevo en `go.mod` da un error con la acción concreta (D7) | ✅ |
| IX. Simplicidad operativa | Sin servicios ni dependencias de Go nuevos; la imagen de resolución es la que ya existe | ✅ |
| X. La IA propone | No aplica | ✅ |

**Flujo y quality gates**: los siete gates aplican igual. La resolución de módulos y el gate de
licencias de dependencias corren donde hoy corren los de Zig: en `lock` y en la preparación de
cada build, antes de compilar.

**Post-diseño**: sin violaciones; Complexity Tracking vacío. No hace falta enmendar la
constitución (la 1.17.0 ya cubre la elección del nivel 2).

## Project Structure

### Documentation (this feature)

```text
specs/013-go-source-builds/
├── plan.md              # este archivo
├── research.md          # D1–D11
├── data-model.md        # manifiesto, lockfile, depsManager, internal/gomod
├── quickstart.md        # validación local, e2e y en packages
├── contracts/
│   └── level2-go.md     # manifiesto, debian/rules, mensajes de lock, toolchain y guía
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code

```text
internal/gomod/                 # nuevo y puro: go.mod (línea go), go.sum, modules.txt, escape, h1 (D3, D7)
internal/supply/
├── gomod.go                    # nuevo: resolvedor en contenedor + verificación h1 contra go.sum
├── zigdeps.go                  # imagen de resolución compartida; PATH con bin/
├── toolchain.go                # quita ToolchainBinary
└── report.go                   # DepsReport.Manager
internal/build/
├── deps.go                     # nuevo: interfaz depsManager, zigManager, goManager (D6)
├── lock2.go                    # lockLevel2/resolveDeps por gestor; toolchainFile con gpg
├── level2.go, hosted.go        # componentes desde Entry.Components(); BuildEnv al srcbuild
├── depslicense.go              # DepDir por gestor
├── lockcmd.go                  # diff de vendor_sha256 y módulos; lista de licencias
└── env.go                      # ZigFetcher → DepsFetcher
internal/lock/lock.go           # VendorSHA256, Dep.Version, Components(), wellFormed
internal/manifest/              # types.go, semantic.go: reglas de deps por gestor
schema/manifest.v1.schema.json  # manager go, patrones de skip y dependency
internal/srcpkg/srcpkg.go       # llave GPG del toolchain en debian/upstream/
internal/srcbuild/srcbuild.go   # PATH con /opt/toolchain/bin; entorno extra del gestor
internal/repo/inputs.go         # componentes desde Entry.Components()
internal/ci/accept.go           # ídem
testdata/gomod/                 # fixtures de go.sum, modules.txt y zips
testdata/fixtures/level2-go/    # tepache-hello-go (e2e)
testdata/project/docs/recompilar-nivel2.md   # paso toolchain con gpg, bin/ y tar -xf
internal/repotest/level2go_test.go           # TestE2ELevel2Go
build-paths.txt                 # + internal/gomod/
docs/operacion-ci.md            # §9 y §10: dependencias del lenguaje y apartado de Go
```

En `packages` (PRs aparte, tras integrar): `debfactory.version`, la guía
`docs/recompilar-nivel2.md` si se publica, y `packages/lazysql/`.

**Structure Decision**: el formato puro de Go va en su propio paquete (`internal/gomod`), como
`internal/zon` para Zig. El resolvedor con contenedor va en `supply`, junto al de Zig. La
elección del gestor va en `build`, el único que orquesta lock y build.

## Complexity Tracking

Sin violaciones que justificar.
