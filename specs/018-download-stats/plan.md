# Implementation Plan: Estadísticas de descargas por paquete

**Branch**: `018-download-stats` | **Date**: 2026-12-27 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/018-download-stats/spec.md`

## Summary

Una vez al día, la PC de publicación pide al hosting cuántas veces se descargó completo cada `.deb`
en cada día UTC terminado, lo atribuye con la auditoría y guarda un archivo de totales por día.

1. **`internal/stats`** (paquete nuevo): fuente de datos detrás de una interfaz (`Source`) con una
   implementación para Cloudflare; atribución de rutas; historial; informe; totales públicos.
2. **`cmd/debfactory`**: `stats collect`, `stats report` y `stats check`
   ([contracts/cli.md](contracts/cli.md)).
3. **`ci/host`**: `debfactory-stats.service` y `.timer`, con la credencial por `LoadCredential`.
4. **`internal/ci`**: `main` y `refresh` avisan por issue si la recogida se atrasa (D7).
5. **Segunda entrega**: `stats/public.json` lo lee `opentepache-site`
   ([contracts/public.md](contracts/public.md)); cambio en `opentepache/site`.

Ningún paquete, índice ni paso de publicación cambia. Sin configuración, la función no existe.

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`).

**Primary Dependencies**: biblioteca estándar y `go.yaml.in/yaml/v3`, ya en uso. Nada nuevo; la
consulta GraphQL es un POST con JSON.

**Storage**: `<data>/stats/` en la PC ([data-model.md](data-model.md)); copia en un bucket privado
con el rclone que ya usa la publicación (D6).

**Testing**: tablas para atribución, historial e informe; `httptest` para el hosting; un reloj
inyectado para los días pendientes. Sin servicios reales.

**Target Platform**: PC de publicación (Debian, usuario `dfpub`, systemd).

**Project Type**: CLI (`debfactory stats …`) más un temporizador de systemd.

**Performance Goals**: informe de un año en menos de 1 s (SC-005 pide 5 s); la recogida normal hace
2 consultas por día pendiente más una de límites.

**Constraints**: solo días terminados; un día se guarda completo o no se guarda; nunca se pide un
dato por persona (FR-011); la publicación no depende de esto (FR-007).

**Scale/Scope**: 45 paquetes, unas 7 suites y 2 arquitecturas: cientos de rutas por día, unos 365
archivos pequeños al año.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | Los manifiestos no cambian; ninguna lógica por paquete | ✅ |
| II. Dos niveles | Los dos se atribuyen por el sha256 del `.deb`, como los registra la auditoría | ✅ |
| III. Cadena de suministro | Nada de lo que se publica cambia. Los datos del hosting son solo números; la ruta se valida antes de usarla | ✅ |
| IV. Licencias | No aplica | ✅ |
| V. No duplicar | No aplica | ✅ |
| VI. Versionado | No aplica | ✅ |
| VII. Reproducible | Los `.deb` y los índices son idénticos con la función encendida o apagada | ✅ |
| VIII. Automatización | Recogida diaria sola; un atraso abre un issue con el motivo (D7) | ✅ |
| IX. Simplicidad | Una orden y un temporizador; sin base de datos, servicio ni Worker. El proveedor está en la configuración y detrás de una interfaz (D1). La copia usa solo operaciones S3 | ✅ |
| X. IA | No aplica: ninguna IA interviene | ✅ |

**Después del diseño**: se mantiene. La API de analíticas no es parte del API S3 estándar, pero solo
la usa esta función opcional: con otro hosting se apaga o se escribe otra `Source`, y la publicación
sigue igual. No hay violaciones que justificar.

## Primera comprobación, antes de escribir el resto

La documentación confirma que la consulta existe en todos los planes y admite filtrar por programa,
pero no si el plan de esta zona da acceso a cada campo. La primera tarea consulta los límites reales
de la zona con el token (quickstart, paso 1):

- **Con `userAgent` disponible**: el plan sigue tal cual.
- **Sin `userAgent`**: se hace la primera entrega con los totales «sin filtrar» y la segunda queda
  bloqueada por FR-009.

El diseño cubre los dos casos, así que el resultado no cambia el código de la primera entrega.

## Project Structure

### Documentation (this feature)

```text
specs/018-download-stats/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md        # órdenes, códigos de salida, configuración
│   └── public.md     # archivo de totales públicos para el sitio
└── tasks.md          # lo crea /speckit-tasks
```

### Source Code (repository root)

```text
internal/stats/
├── stats.go          # Package stats: tipos y configuración
├── cloudflare.go     # Source sobre la API de analíticas
├── attribute.go      # ruta del pool → paquete, versión y arquitectura
├── store.go          # <data>/stats: días, escritura atómica, copia
├── collect.go        # días pendientes, recogida, «sin datos»
├── report.go         # informe en texto y JSON
└── public.go         # totales públicos (segunda entrega)
cmd/debfactory/stats.go
internal/ci/notify.go             # checkStats, junto a checkExpiry
internal/ci/doctor.go             # estado de la recogida
ci/host/debfactory-stats.service
ci/host/debfactory-stats.timer
ci/host/setup.sh                  # instala las unidades
justfile                          # stats; tool-install mueve tools/current
docs/operacion-ci.md              # token, bucket privado, uso
```

En `opentepache/site`, segunda entrega: `internal/model` y `internal/render`.

**Structure Decision**: un paquete nuevo, porque nada de `internal/repo` ni de `internal/ci` depende
de las estadísticas; solo `internal/ci` lee su estado para avisar.

## Complexity Tracking

Sin violaciones.
