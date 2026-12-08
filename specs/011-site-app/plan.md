# Implementation Plan: Sitio web como aplicación propia

**Branch**: `011-site-app` | **Date**: 2026-12-08 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/011-site-app/spec.md`

## Summary

El sitio web sale de debfactory y pasa a una aplicación propia, `opentepache-site`, en el
repositorio `opentepache/site`. El corte es el modelo del sitio (`site.json`, `schema: 1`), que ya
separaba la construcción del modelo de la generación de páginas desde la fase 006 (D1):

1. **debfactory** arma y verifica el modelo, y lo **exporta** a `<data>/site/site.json` en cada
   publicación, retiro, refresco o acción `site` (D2). Después ejecuta la aplicación instalada con
   un entorno mínimo, y él mismo abre o cierra el issue `site` (D5).
2. **`opentepache-site publish`** toma `<data>/lock` y comprueba que `site.json` corresponde a la
   generación vigente (D3, D4). Después genera el árbol y lo sube con el borrado diferido de la
   fase 006. Se puede ejecutar a mano o con un temporizador, sin CI (D10).
3. **Releases verificados**: la aplicación tiene releases `vX.Y.Z` atestados, y `just
   site-install` los instala en la PC tras verificar la atestación (D6).
4. **Hosting sin cambios ni costo nuevo** (decisión del clarify): el sitio sigue en el bucket y con
   las credenciales del repositorio APT. La aplicación nunca genera, sube ni borra rutas reservadas
   del repositorio, solo borra lo que está en su registro de subida y nunca borra los archivos
   protegidos de la raíz (iconos, `robots.txt` y verificaciones de buscadores) (D7). El bucket propio con un
   Worker queda como mejora futura.
5. **Migración sin cortes**: se hace en cinco pasos con dos releases de debfactory, sin tocar el
   hosting. El primero agrega la exportación y la ejecución de la aplicación sin activarlas; el
   último quita el generador interno (D8).

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`) en los dos repositorios.

**Primary Dependencies**: las mismas que hoy usa el sitio: `html/template`, `go:embed` y
`go.yaml.in/yaml/v3` para las traducciones, y rclone para subir. Además, `gh` (`release download` y
`attestation verify`) en la PC para instalar. Sin dependencias Go nuevas.

**Storage**: archivos.
- `<data>/site/site.json`: nuevo, el contrato.
- `<data>/site/<digest>/`: el árbol generado, como hoy.
- `<data>/sync/<dest>.site.json`: el registro, ahora de la aplicación.
- `/srv/debfactory/site/`: releases, `current` y `config.yaml`.
- R2: el bucket `debfactory-apt` de siempre, sin cambios.

**Testing**: `go test` en los dos repositorios.
- Las pruebas del render y de la subida de la fase 006 se mudan con su código.
- Prueba de contrato con el fixture `testdata/site/site.json`.
- Prueba de paridad durante la migración (SC-004).
- Pruebas de la ejecución de la aplicación desde debfactory con un binario falso que fija el
  código de salida.
- E2E de `internal/repotest`: publica con un binario falso de la aplicación, que comprueba el
  `site.json` exportado y responde como la real. La prueba real (aplicación más fixture exportado)
  vive en el repositorio del sitio.

**Target Platform**: la PC Debian amd64 de publicación (usuario `dfpub`). El hosting (R2 y la
regla de reescritura de Cloudflare) no cambia.

**Project Type**: dos CLI (`debfactory` y `opentepache-site`).

**Performance Goals**:
- Tras una publicación, el sitio en línea en 1–2 minutos, igual que hoy (SC-003).
- Regeneración manual en menos de 5 minutos (SC-002).

**Constraints**:
- La aplicación no usa la llave ni tokens de GitHub, y nunca toca rutas del repositorio APT.
- Las URLs y el hosting no cambian.
- Sin costos nuevos de hosting.
- Un fallo del sitio no afecta la publicación de paquetes.

**Scale/Scope**:
- Unos 30 paquetes y unos cientos de páginas (decenas de KB cada una).
- Se mudan unas 1 400 líneas de Go (render, SEO, i18n y subida), más plantillas y recursos.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | Sin cambios en manifiestos. `site.app` es configuración, y el sitio sigue saliendo solo de datos (`site.json`) | ✅ |
| II. Dos niveles | No aplica | ✅ |
| III. Cadena de suministro | La aplicación se instala solo desde releases atestados, verificados con `gh attestation verify` (repositorio y workflow exactos) antes de usarlos (FR-017). La aplicación nunca genera, sube ni borra rutas del repositorio APT (FR-016a), y un `InRelease` alterado lo rechazaría `apt` | ✅ |
| IV. Licencias | No aplica. El repositorio nuevo usa la misma licencia que debfactory | ✅ |
| V. No duplicar | No aplica | ✅ |
| VI. Versionado | No aplica a paquetes. La aplicación usa SemVer, y el contrato tiene su `schema` | ✅ |
| VII. Reproducible y verificable | El modelo se sigue verificando contra los índices de la generación antes de exportar (FR-012). Los binarios de la aplicación se compilan con la receta reproducible de `tool.yml`. Las páginas dicen qué versión las generó (FR-018) | ✅ |
| VIII. Automatización | El flujo sigue actualizando el sitio solo, y el issue `site` se abre y se cierra solo (FR-009, FR-010). El temporizador repara un sitio atrasado sin intervención | ✅ |
| IX. Simplicidad operativa | Todo corre en la PC y en el hosting que ya existe, sin costos nuevos; no hay servicios nuevos en la PC (solo un temporizador systemd). El segundo repositorio está en Complexity Tracking | ✅ (justificado) |
| X. La IA propone | No aplica | ✅ |

**Seguridad (III y IX)**:
- La aplicación del sitio corre en la PC que tiene la llave, como `dfpub`. Ese riesgo se acota
  así:
  1. solo se ejecutan binarios atestados e instalados por el mantenedor;
  2. debfactory la ejecuta con un entorno mínimo, sin `GNUPGHOME` ni tokens;
  3. nunca toca rutas reservadas del repositorio y solo borra lo de su registro (FR-016a).

  Comparte las credenciales de rclone con el repositorio APT (decisión del clarify, por costo). Es
  el mismo riesgo que hoy tiene el generador interno, que sube con esas credenciales desde el
  propio debfactory.
- Ejecutarla con un usuario aparte, sin acceso a `<data>/gnupg`, sería más fuerte, pero obligaría
  a separar los permisos de `<data>`. Queda anotado como mejora futura, no como requisito de esta
  fase.

**Post-diseño**: sin violaciones. La única entrada de Complexity Tracking es el segundo
repositorio, que es una decisión del mantenedor. No hace falta enmendar la constitución.

## Project Structure

### Documentation (this feature)

```text
specs/011-site-app/
├── plan.md              # este archivo
├── research.md          # D1–D10
├── data-model.md        # site.json, serial vigente, instalación, configuración, registro, rutas, migración
├── quickstart.md        # validación de punta a punta
├── contracts/
│   ├── site-data.md     # contrato del archivo de datos (schema 1)
│   ├── cli.md           # opentepache-site, debfactory site export, etapa site, just site-install
│   └── hosting.md       # hosting sin cambios, rutas reservadas, ci doctor, mejora futura
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code

**Repositorio nuevo `opentepache/site`**:

```text
cmd/opentepache-site/main.go     # publish, preview, serve, version
internal/model/                  # tipos de site.json (schema 1) y su lectura estricta
internal/render/                 # render.go, seo.go, i18n.go, embed.go (desde debfactory internal/site)
internal/render/templates/       # base, index, package, provenance (sin cambios)
internal/render/assets/          # site.css, site.js, iconos (sin cambios)
internal/render/i18n/            # en.yaml, es.yaml
internal/upload/                 # subida por fases, registro y borrado diferido (desde internal/sync/site.go)
internal/lock/                   # flock no bloqueante de <data>/lock
internal/config/                 # config.yaml de la PC
internal/version/                # versión fijada por -ldflags (FR-018)
testdata/site/site.json          # copia del fixture del contrato
testdata/parity/debfactory.version   # commit de debfactory para la prueba de paridad
.github/workflows/check.yml      # just check en PR
.github/workflows/release.yml    # compila, atesta y publica vX.Y.Z
justfile                         # check, site (vista previa), site-serve
```

**debfactory**:

```text
internal/site/model.go           # se queda: Load, FromData; + Export (atómico, con <data>/lock)
internal/site/verify.go          # se queda
internal/site/commands.go        # se queda (parte del modelo)
internal/site/{render,seo,i18n,embed}.go, templates/, assets/, i18n/   # se quitan en el release B
internal/sync/site.go            # release A: se usa si site.app está vacío; se quita en el release B
internal/ci/site.go              # export + ejecutar site.app con entorno mínimo; issue site
internal/ci/doctor.go            # SiteChecks: iconos y robots.txt, versión del sitio, último disparo del temporizador
internal/config/config.go        # site.app
cmd/debfactory/site.go           # site export; se quitan build/serve/sync/data en B
testdata/site/site.json          # fixture del contrato (nuevo)
ci/host/opentepache-site.{service,timer}   # temporizador de la PC; setup.sh los instala
justfile                         # site-install; site y site-serve se quitan en B
docs/operacion-ci.md             # § 7 (sitio web) reescrita
```

**Structure Decision**:
- El repositorio nuevo sigue la misma estructura que debfactory: Go, `internal/`, `justfile` y un
  workflow de release como `tool.yml`.
- En debfactory, los cambios se concentran en `internal/site` (queda solo el modelo), en
  `internal/ci/site.go` y en la operación de la PC (`justfile` y `ci/host/`).

## Orden sugerido

1. **US1 + US2 en el repositorio nuevo**: mudar el código y agregar la prueba de paridad. Luego
   `publish` con bloqueo, serial y códigos de salida, el workflow de release y la receta
   `site-install` en debfactory. Con esto ya se puede regenerar a mano.
2. **debfactory release A**: `site export`, la ejecución de `site.app` desde la etapa `site` y
   `SiteChecks`. Sin activarlo, no cambia nada.
3. **PC**: `just site-install`, `publish --dry-run` y `publish`, verificados con los escenarios 3 y
   7 del quickstart. Luego el PR en `packages` con `site.app` (US3).
4. **Temporizador** (US4).
5. **debfactory release B**: quitar el generador interno y actualizar la documentación (SC-006).

## Complexity Tracking

| Violation | Why Needed | Simpler Alternative Rejected Because |
|-----------|------------|-------------------------------------|
| Segundo repositorio y segundo binario | Es una decisión del mantenedor (spec): cambiar el sitio sin release de debfactory ni PR en `packages` (FR-001, FR-002). | Un binario aparte en el mismo repositorio seguiría atando los releases del sitio a los de debfactory. |
