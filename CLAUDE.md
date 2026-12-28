# debfactory

Guía de trabajo para agentes de código en este repositorio. **La constitución
(`.specify/memory/constitution.md`) prevalece sobre este archivo**: ante cualquier diferencia,
manda ella. Aquí no se copian sus reglas; solo lo que hace falta para trabajar en el código.

debfactory construye, prueba, firma y publica OpenTepache, un repositorio APT de software libre
reciente (ver `README.md`). Los paquetes y el estado publicado viven en otro repositorio,
`opentepache/packages`; este solo tiene la herramienta.

## Comandos

- `go test ./internal/<paquete>/`: iterar rápido sobre un paquete.
- `just check`: lo que debe pasar antes de un PR (~7 min): gofmt, `go vet`, `go test ./...`,
  pruebas `-tags integration` de `repo`, `sign` y `ci`, `ci-lint` y `validate`.
- `just bin`: compila `bin/debfactory`. `just --list` muestra las demás recetas.
- `just e2e`: prueba completa de la herramienta (≤ 15 min), solo cuando el cambio la toca.

## Mapa del código

- `cmd/debfactory/`: la CLI (órdenes `ci`, `repo`, `site`, `stats` y las del flujo de paquetes).
- `internal/`, en el orden del flujo:
  - `manifest`, `config`, `lock`: manifiestos (`schema/manifest.v1.schema.json`), configuración
    compartida y lockfiles con los hashes verificados.
  - `fetch`: descargas con caché direccionada por sha256.
  - `supply`: firmas, procedencia (SLSA y atestaciones de release), tarball contra tag,
    Scorecard y resumen del cambio entre versiones.
  - `license`: gate de licencias (SPDX, licensecheck, allowlist).
  - `build`: orquesta lock y build. `assemble`: extrae el artefacto y arma el árbol.
    `pkg`: el `.deb` con nfpm. `srcpkg` y `srcbuild`: nivel 2 (compilación desde el fuente).
  - `lint` (lintian) e `installtest` (instalación por suite y arquitectura), en contenedores
    (`container`).
  - `repo`, `sign`, `sync`, `restore`: repositorio APT, llavero, subida y reconstrucción.
  - `ci`, `forge`, `watch`: pipeline de GitHub Actions, cliente REST de GitHub y detector de
    versiones upstream.
  - `site`, `verify`: modelo y exportación del sitio web (`site.json`; las páginas las genera
    [opentepache/site](https://github.com/opentepache/site)) y verificación pública de un `.deb`.
  - `stats`: totales de descargas por paquete según el hosting, sin datos de personas (specs/018).
  - `report`, `redact`, `version`, `zon`, `gomod`, `cargolock`, `testutil`, `repotest`: errores
    tipados, filtrado de secretos, commit compilado, parsers de `build.zig.zon`, de `go.mod`/
    `go.sum`/`vendor/modules.txt` y de `Cargo.lock`/`Cargo.toml`, y apoyo de pruebas.
- `ci/workflows/`: los workflows de `packages` (se copian allí; no corren en este repo).
  `ci/runner/`: imagen y scripts del runner propio. `ci/host/`: servicios systemd, nftables y
  `setup.sh` de la PC de publicación.
- `specs/NNN-*/`: specs de speckit (spec, plan, research, tasks, contracts) de cada fase.
- `docs/`: operación del CI (`operacion-ci.md`), de la llave y verificación pública.

Cada paquete Go abre con un comentario `// Package …` que dice qué hace y qué spec lo define.

## Convenciones

- Código, comentarios, docs y mensajes de commit en español; las palabras de RFC 2119 (MUST,
  SHOULD, MAY) se quedan en inglés.
- En los manifiestos, los valores y `debian/` van en inglés; los comentarios YAML, en español.
- Commits como `área: qué cambia (#PR)` con un cuerpo que explique el porqué. Sin
  `Co-Authored-By`, sin enlaces de sesión ni pies de página generados en commits, PR o issues.
- Las features nuevas siguen el flujo de speckit (`/speckit-specify` → `plan` → `tasks` →
  `implement`); el `plan.md` incluye el Constitution Check.
- Las pruebas no llaman a servicios reales: usan servidores falsos (`httptest`) y los fixtures
  de `internal/testutil` y `testdata/`.

## Después de integrar un cambio

`packages` fija la herramienta por commit en `debfactory.version`. Tras integrar aquí, se abre un
PR en `packages` que sube ese archivo (con commit firmado) y copia `ci/workflows/*.yml` a
`.github/workflows/` si cambiaron.
