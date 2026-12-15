# Implementation Plan: Catálogo del sitio con buscador, categorías y derivadas

**Branch**: `015-site-catalog` | **Date**: 2026-12-15 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/015-site-catalog/spec.md`

## Summary

El sitio pasa de una tabla única a un catálogo navegable: la portada conserva todos los paquetes
en filas compactas con buscador, hay una página de catálogo y una por categoría, y las páginas
nombran las derivadas que usan cada suite. El cambio cruza los tres repositorios:

1. **debfactory**:
   - campo obligatorio `categories` en el manifiesto (uno o más valores de una lista cerrada de 12,
     D1 y D2);
   - bloque `site.derivatives` en la configuración (D3);
   - los dos campos opcionales nuevos en `site.json` (D7);
   - `category` como nombre reservado (D6).
2. **opentepache-site**:
   - portada compacta con buscador; el `ItemList` se muda al catálogo para caber en 100 KB con 150
     paquetes (D4);
   - buscador de mejora progresiva en `site.js`, sin dependencias (D5);
   - `/packages/` y `/packages/category/<id>/` con su SEO (D6);
   - categorías en la ficha del paquete;
   - derivadas en la portada, la guía, la disponibilidad y el JSON-LD (D8);
   - traducciones de las 12 categorías.
3. **packages**: un solo PR con `debfactory.version`, `categories` en los 43 manifiestos (reparto
   propuesto en D2) y `site.derivatives` (Linux Mint 22, LMDE 6 y 7, Pop!_OS 24.04 y 26.04).

Orden: release del sitio, release de debfactory, PR de `packages` (contrato site-data). Nada de
esto cambia un `.deb`, un índice ni la detección de la suite; Kali sigue fuera.

## Technical Context

**Language/Version**: Go 1.26 (`GOTOOLCHAIN=local`) en debfactory y opentepache-site. JavaScript
ES5 sin dependencias en `site.js` (como hoy).

**Primary Dependencies**: las de hoy. Nada nuevo: `html/template`, `encoding/json`, el validador
de JSON Schema que ya usa `internal/manifest`.

**Storage**: manifiestos y `config/debfactory.yaml` en `packages`; `<data>/site/site.json` en la
PC; páginas en R2. Sin formatos nuevos: dos campos opcionales en `site.json`, un campo en el
manifiesto y un bloque en la configuración.

**Testing**:
- debfactory: pruebas del schema y de `Check` (categorías, `category` reservado), de la carga de la
  configuración (derivadas), y la prueba de contrato del fixture `site.json`.
- opentepache-site: `render_test`, `quality_test` (100 KB, `checkPage`), `guide_test` y pruebas
  nuevas del catálogo, las categorías, las derivadas y un fixture generado de 150 paquetes.
- Sin servicios reales (`httptest` y fixtures).

**Target Platform**: la PC de publicación (Debian, amd64) y navegadores actuales; el sitio
funciona sin JavaScript.

**Project Type**: CLI (debfactory) + generador de sitio estático (opentepache-site) + datos
(packages).

**Performance Goals**: el buscador filtra 150 filas sin retraso perceptible en cada tecla.

**Constraints**: cada página < 100 KB con CSS y JS (FR-018); sin peticiones a terceros ni
bibliotecas JS; accesible; mismas claves en los dos idiomas; ningún cambio en lo publicado del
repositorio APT.

**Scale/Scope**: 43 paquetes hoy, diseño probado con 150; 12 categorías; 5 derivadas iniciales.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principio | Cómo se cumple | Estado |
|-----------|----------------|--------|
| I. Declarativo | La categoría es un campo genérico del schema, no lógica por paquete. Las derivadas son datos de la configuración. Agregar un paquete sigue siendo agregar su manifiesto, ahora con `categories` (D1) | ✅ |
| II. Dos niveles | Sin cambios | ✅ |
| III. Cadena de suministro | Sin cambios: nada toca descargas, hashes ni firmas | ✅ |
| IV. Licencias | Sin cambios | ✅ |
| V. No duplicar | Sin cambios: nombrar derivadas no agrega paquetes | ✅ |
| VI. Versionado | Sin cambios; ningún `.deb` cambia, así que no sube ninguna `revision` | ✅ |
| VII. Reproducible y verificable | Las páginas se generan de forma determinista desde `site.json` (la prueba de determinismo sigue). Las procedencias y la verificación pública no cambian | ✅ |
| VIII. Automatización | Un paquete nuevo sin `categories` falla en el gate 1 con un mensaje que nombra el campo y la lista admitida; el detector de versiones no crea manifiestos, así que no le afecta | ✅ |
| IX. Simplicidad operativa | Sin servicios ni herramientas nuevas. El buscador vive en el `site.js` de hoy. Se explica en un párrafo y se opera con los comandos de siempre (release del sitio, `tool-install`, PR) | ✅ |
| X. La IA propone | El reparto de categorías es una propuesta que el mantenedor revisa en el PR de `packages`; no toca la allowlist ni firma nada | ✅ |
| Alcance: suites | Las derivadas **no** son suites: no tienen imagen ni pruebas propias y el sitio las presenta como "basadas en" una suite probada (FR-016, D3). Las suites soportadas no cambian | ✅ |
| Alcance: arquitecturas | La portada deja de mostrar arquitecturas, pero la página de cada paquete las sigue mostrando, que es lo que exige la regla de exclusión de arquitecturas (D4) | ✅ |

**Flujo y quality gates**: el gate 1 (validación del manifiesto) gana una regla; los demás no
cambian. El paso `site` sigue sin poder bloquear la publicación de paquetes.

**Post-diseño**: no hay violaciones y Complexity Tracking queda vacío. La única dependencia de
orden entre repositorios (herramienta nueva y manifiestos llenos en el mismo PR) la detecta el job
`verify`.

## Project Structure

### Documentation (this feature)

```text
specs/015-site-catalog/
├── plan.md              # este archivo
├── research.md          # D1–D9: campo, lista cerrada y reparto, derivadas, presupuesto, buscador, rutas, contrato, SEO
├── data-model.md        # manifiesto, configuración, site.json, modelo y páginas del sitio
├── quickstart.md        # validación en el sitio, en debfactory y en packages
├── contracts/
│   ├── site-data.md     # campos nuevos de site.json y orden de releases
│   └── pages.md         # rutas, títulos, buscador, derivadas, llms.txt y límites
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code

```text
debfactory/
├── schema/manifest.v1.schema.json     # categories (enum, minItems, uniqueItems, required); "category" reservado
├── internal/manifest/types.go         # Manifest.Categories, Categories, ReservedNames
├── internal/manifest/*_test.go        # schema = lista; mensajes
├── internal/config/config.go          # Site.Derivatives y su validación
├── internal/site/model.go             # export de categories y derivatives
├── testdata/                          # manifiestos con categories; site.json regenerado
└── docs/operacion-ci.md               # derivadas y categorías en la operación del sitio

site/ (opentepache-site)
├── internal/model/model.go            # Categories, Derivatives, ReservedNames += category
├── internal/render/render.go          # páginas catalog y category; funciones de plantilla
├── internal/render/seo.go             # JSON-LD CollectionPage, operatingSystem, sitemap, llms.txt
├── internal/render/templates/         # index.html (compacta), catalog.html, category.html, package.html, guide.html
├── internal/render/assets/site.js     # buscador
├── internal/render/assets/site.css    # fila compacta, buscador, chips de categoría
├── internal/render/i18n/{en,es}.yaml  # categorías, catálogo, buscador, derivadas
└── testdata/site/                     # fixtures con categorías y derivadas

packages/
├── debfactory.version
├── config/debfactory.yaml             # site.derivatives
└── packages/*/*.yaml                  # categories (43)
```

**Structure Decision**: los tres repositorios de siempre, cada uno con su PR, en el orden del
contrato site-data. No hay módulos ni directorios nuevos fuera de dos plantillas del sitio.

## Complexity Tracking

Sin violaciones.
