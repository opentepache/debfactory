# Tasks: Catálogo del sitio con buscador, categorías y derivadas

**Input**: los documentos de `specs/015-site-catalog/`: plan, research D1–D9, data-model,
contracts/site-data.md, contracts/pages.md y quickstart.

**Tests**: sí. El proyecto exige pruebas sin servicios reales (fixtures y `httptest`), y el
quickstart y los contratos definen qué se comprueba.

**Repositorios**: las rutas sin prefijo son de debfactory (`~/Develop/debfactory`). `site/` es
opentepache-site (`~/Develop/site`) y `packages/` es opentepache/packages (`~/Develop/packages`).

**Organization**: por historia de la spec.
- La fase 2 reserva `category` en los dos repositorios y prepara el fixture de 150 paquetes.
- US1: portada compacta, buscador y página del catálogo, solo en el sitio.
- US2: categorías en los tres repositorios.
- US3: derivadas en los tres repositorios.

## Format: `[ID] [P?] [Story] Description`

## Phase 1: Setup

- [X] T001 Crear la rama `015-site-catalog` en `site/` desde `main` (ya existe en debfactory).
  Leer, para ubicar los cambios:
  - en el sitio: `site/internal/render/render.go` (`Build`, `funcs`, `page`),
    `site/internal/render/seo.go` (`homeSEO`, `sitemap`, `llms`), las plantillas `index.html` y
    `package.html`, `site/internal/render/assets/site.js` y `site.css`, y las pruebas `render_test.go`,
    `quality_test.go` y `fixture_test.go`;
  - en debfactory: `internal/manifest/types.go`, `internal/manifest/semantic.go`,
    `internal/manifest/load_test.go` (`TestParseReserved`), `internal/config/config.go`
    (`Site`, `validate`) e `internal/site/model.go` (`loadPackage`, `Build`).

---

## Phase 2: Foundational

**Purpose**: lo que bloquea a todas las historias. `category` se reserva en el mismo ciclo en los
dos repositorios (FR-006).

- [X] T002 [P] Agregar `category` a `ReservedNames` en `internal/manifest/types.go` y al `enum` de
  nombres reservados de `schema/manifest.v1.schema.json`; actualizar el comentario de
  `ReservedNames` (`/packages/category/` del sitio). `TestParseReserved` ya lo cubre: correr
  `go test ./internal/manifest/`.
- [X] T003 [P] Agregar `category` a `ReservedNames` en `site/internal/model/model.go` (comentario
  incluido) y al caso de `TestReservedNames` en `site/internal/model/model_test.go`.
- [X] T004 [P] En `site/internal/render/fixture_test.go`, agregar `bigFixture(t, n int)
  *model.Model`, que parte del fixture `site.json` y genera `n` paquetes sintéticos con nombre,
  resumen en los dos idiomas de largo realista (≈60 caracteres), dos categorías y una versión
  disponible en todas las suites. Lo usan las pruebas de tamaño de US1 y US2 (research D4).

**Checkpoint**: `go test ./...` pasa en los dos repositorios.

---

## Phase 3: User Story 1 - Encontrar un paquete con el buscador (Priority: P1) 🎯 MVP

**Goal**: portada con todos los paquetes en filas compactas y un buscador; página `/packages/` con
el mismo buscador. Solo en el sitio, con el `site.json` de hoy.

**Independent Test**: con el fixture, el buscador filtra por nombre y resumen, anuncia el número de
resultados y, sin JavaScript, la lista completa está en el HTML; con 150 paquetes la portada y el
catálogo pesan < 100 KB con CSS y JS.

### Tests for User Story 1

- [X] T005 [P] [US1] En `site/internal/render/catalog_test.go`, `TestCatalogPage`:
  - existen `packages/index.html` y `es/packages/index.html`, con cada paquete del fixture una sola
    vez, enlace canónico, `hreflang` en ↔ es, `CollectionPage` + `ItemList` + `BreadcrumbList` en
    el JSON-LD, meta descripción ≤170 caracteres y entrada en `sitemap.xml` con `lastmod` =
    `updated`;
  - la portada ya no lleva `ItemList` en su JSON-LD y enlaza a `/packages/`;
  - el menú "paquetes" lleva a `/packages/`.
- [X] T006 [P] [US1] En `site/internal/render/catalog_test.go`, `TestSearchMarkup`: en la portada y
  en el catálogo, un `<form role="search" hidden>` con `<label for="q">` y `<input id="q"
  type="search">`, una región `aria-live="polite"`, y una fila por paquete con nombre, resumen,
  versión y disponibilidad, sin columnas de fecha ni de arquitecturas (contracts/pages.md).
- [X] T007 [P] [US1] En `site/internal/render/quality_test.go`, `TestBudget150`: con
  `bigFixture(t, 150)`, la portada (en y es) y el catálogo pesan < 100 KB con CSS y JS
  (`MaxPageBytes`, FR-018, SC-006). Ajustar el conteo de páginas de `TestQuality`,
  `TestSEO` (sitemap) y `TestLanguages` al catálogo nuevo.

### Implementation for User Story 1

- [X] T008 [US1] Fila compacta en `site/internal/render/templates/index.html`: una tabla con las
  columnas Paquete (nombre con enlace y resumen debajo, con `lang="en"` cuando el resumen no está
  traducido), Versión y Disponible en; sin fecha ni arquitecturas (research D4). Extraer la fila a
  un `{{define "pkgrow"}}` en `site/internal/render/templates/rows.html` (parseado con cada
  plantilla en `parse`) para reutilizarla en el catálogo y las categorías. Cada `<tr>` lleva
  `data-q` con el texto de búsqueda (T010).
- [X] T009 [US1] Formulario del buscador en `site/internal/render/templates/rows.html`
  (`{{define "search"}}`): `<form role="search" hidden>`, `<label for="q">`, `<input id="q"
  type="search" autocomplete="off">`, `<p class="search-count" aria-live="polite"></p>` y el
  mensaje vacío con el enlace de solicitar un paquete (`request_link`). Incluirlo en la portada
  antes de la tabla.
- [X] T010 [US1] Función de plantilla `searchText` en `site/internal/render/render.go`: devuelve el
  texto que no se ve en la fila, normalizado como lo hará `site.js` (NFD sin diacríticos,
  minúsculas): los nombres de sus categorías en los dos idiomas (vacío hasta US2) y, en la página
  en español, el resumen en inglés. `go.mod` no trae `golang.org/x/text` y no se agrega: quitar
  diacríticos con una tabla mínima (á é í ó ú ü ñ y sus mayúsculas) más `strings.ToLower`.
- [X] T011 [US1] Buscador en `site/internal/render/assets/site.js`, dentro de `ready()` y sin
  dependencias: mostrar el formulario; normalizar la consulta (`normalize("NFD")`, quitar
  `[̀-ͯ]`, minúsculas); partirla en palabras y ocultar las filas donde no aparecen todas
  en nombre + resumen + `data-q`; anunciar `search_count` / `search_none` en la región viva tras
  300 ms sin escribir; Escape vacía; `?q=` de la URL rellena y filtra al cargar; el envío del
  formulario no recarga. Los textos llegan como atributos `data-*` del formulario.
- [X] T012 [US1] Estilos en `site/internal/render/assets/site.css`: fila compacta (menos alto que
  la actual, resumen en una línea con elipsis en pantallas anchas) y el buscador, con contraste
  suficiente en los dos temas (`TestContrast` sigue).
- [X] T013 [US1] Página del catálogo: plantilla `site/internal/render/templates/catalog.html` (h1,
  introducción, buscador, tabla con `pkgrow`), y en `site/internal/render/render.go` renderizarla
  en `langRoot(lang)+"packages/"` con `alts`. Su SEO en `site/internal/render/seo.go`:
  `catalogSEO` con título, descripción y JSON-LD `CollectionPage` con el `ItemList` que sale de
  `homeSEO`, más `crumbs`. Agregar `packages/` al sitemap con `lastmod` = `updated`.
- [X] T014 [US1] Traducciones en `site/internal/render/i18n/en.yaml` y `es.yaml` (mismas claves):
  `catalog_title`, `catalog_intro`, `catalog_seo_title`, `catalog_seo_desc`, `search_label`,
  `search_placeholder`, `search_count` (con `%d`), `search_none`, `see_catalog`, `col_summary`.
  Cambiar el enlace "paquetes" del menú en `site/internal/render/templates/base.html` a
  `{{.Home}}packages/`, y poner `see_catalog` bajo la tabla de la portada.
- [X] T015 [US1] En `site/internal/render/seo.go`, `llms`: enlace al catálogo junto a la línea del
  sitio web.

**Checkpoint**: `just check` en `site/` pasa; US1 se puede publicar sola (release del sitio).

---

## Phase 4: User Story 2 - Explorar por categoría (Priority: P2)

**Goal**: el campo `categories` en el manifiesto, su exportación, las páginas de categoría y los
43 manifiestos llenos.

**Independent Test**: con un fixture con categorías, existe una página por categoría con paquetes
y por idioma, con su SEO y en el sitemap; un manifiesto sin `categories` o con un valor fuera de la
lista falla.

### Tests for User Story 2

- [X] T016 [P] [US2] En `internal/manifest/load_test.go`: `TestCategoriesSchema`, el `enum` de
  `categories` en el schema es exactamente `manifest.Categories` (mismo orden); `TestParseCategories`
  con tres casos que fallan nombrando `categories`: ausente, `[]` (data-model §1: "al menos una
  categoría"), un valor fuera de la lista y uno repetido; y un caso válido con dos valores.
- [X] T017 [P] [US2] En `internal/site/model_test.go`: el modelo exporta `categories` en el orden de
  `manifest.Categories` aunque el manifiesto las declare en otro orden, y omite el campo para un
  paquete publicado sin manifiesto.
- [X] T018 [P] [US2] En `site/internal/render/category_test.go`, `TestCategoryPages`: con un fixture
  con categorías, existe `packages/category/<id>/index.html` (y en `es/`) para cada categoría con
  paquetes y no para las vacías; título y meta descripción con el nombre traducido (≤170
  caracteres); `CollectionPage` + `ItemList` + `BreadcrumbList` (portada → paquetes → categoría);
  `lastmod` = publicación más reciente de sus paquetes; el catálogo tiene el índice con el número
  de paquetes por categoría; la página de un paquete enlaza a sus categorías; una categoría
  desconocida se muestra con su identificador y no rompe el render; con `bigFixture(t, 150)` la
  categoría más grande pesa < 100 KB.

### Implementation for User Story 2

- [X] T019 [US2] En `internal/manifest/types.go`: `Manifest.Categories []string` (`yaml:"categories"`)
  y `var Categories = []string{"terminal", "shell", "editors", "tui", "files", "git", "ci",
  "containers", "programming", "system", "web", "security"}` con su comentario (orden de
  presentación; el schema debe coincidir).
- [X] T020 [US2] En `schema/manifest.v1.schema.json`: propiedad `categories` (`type: array`,
  `minItems: 1`, `uniqueItems: true`, `items.enum` = la lista de T019) y agregarla a `required`.
  Si el validador no da los mensajes de data-model §1, agregar la comprobación en
  `internal/manifest/semantic.go` con esos textos.
- [X] T021 [US2] Agregar `categories` a todos los manifiestos de prueba de debfactory para que
  sigan pasando o fallando por lo que prueban: `testdata/project/packages/*/`,
  `testdata/fixtures/*/`, `testdata/manifests/valid/`, `testdata/manifests/invalid/`,
  `testdata/negative/` y los que generen las pruebas en código (buscar `summary:` en `*_test.go`
  e `internal/testutil`). Correr `just check`.
- [X] T022 [US2] En `internal/site/model.go`: `Package.Categories []string`
  (`json:"categories,omitempty"`), llenado en `loadPackage` desde el manifiesto y ordenado según
  `manifest.Categories`.
- [X] T023 [US2] Regenerar `testdata/site/site.json` y `level2.json` con
  `go test ./internal/site/ -run TestExportFixture -update` y copiarlos a `site/testdata/site/`.
- [X] T024 [P] [US2] En `site/internal/model/model.go`: `Package.Categories []string`
  (`json:"categories"`), `var Categories` (copia de la lista de T019, con el comentario de que cambia
  en el mismo ciclo que debfactory), `CategoryIDs(m)`: las categorías con paquetes, en el orden de
  `Categories` y después las desconocidas, y `CategoryPackages(m, id)`.
- [X] T025 [P] [US2] Traducciones `cat_<id>` y `cat_<id>_desc` de las 12 categorías (research D2) y
  `categories_title`, `cat_seo_title` (con `%s`) en `site/internal/render/i18n/en.yaml` y
  `es.yaml`. Función de plantilla `catName` en `site/internal/render/render.go` que cae al
  identificador si falta la clave. Para el aviso, agregar `Warn func(string)` a `Options` en
  `site/internal/render/render.go` (hoy no hay registro de avisos) y conectarlo a `stderr` en
  `site/cmd/opentepache-site/main.go`; avisa una vez por categoría desconocida.
- [X] T026 [US2] Plantilla `site/internal/render/templates/category.html` (h1 con el nombre,
  descripción, tabla con `pkgrow`, lista de las demás categorías) y su render en
  `site/internal/render/render.go` en `langRoot(lang)+"packages/category/"+id+"/"`. `categorySEO`
  en `site/internal/render/seo.go` (`cat_seo_title`, descripción `cat_<id>_desc` + número de
  paquetes, `CollectionPage` + `ItemList`, `crumbs` con dos niveles). Agregar cada categoría al
  sitemap con la fecha más reciente de sus paquetes.
- [X] T027 [US2] Categorías en las páginas existentes: índice de categorías con su número en
  `site/internal/render/templates/catalog.html`; las categorías de cada paquete como enlaces en la
  fila del catálogo y en la ficha de `site/internal/render/templates/package.html`; `searchText`
  (T010) suma los nombres de las categorías en los dos idiomas.
- [X] T028 [US2] En `site/internal/render/seo.go`, `llms`: `Categories: …` en cada paquete y una
  sección `## Categories` con el enlace de cada una (contracts/pages.md).
- [ ] T029 [US2] En `packages/`, en la rama del PR de herramienta (T041): agregar `categories` a
  los 43 manifestos `packages/packages/*/*.yaml` según la tabla de research D2, después de
  `summary`, con un comentario en español solo si el reparto no es obvio.

**Checkpoint**: `just check` en los dos repositorios; el sitio genera las 12 páginas de categoría
con el fixture.

---

## Phase 5: User Story 3 - Saber que funciona en mi derivada (Priority: P3)

**Goal**: derivadas declaradas en la configuración, exportadas y nombradas en el sitio.

**Independent Test**: con Linux Mint 22 → `noble` en la configuración, la portada, la guía y la
página de un paquete en `noble` la nombran y su JSON-LD la incluye; la de un paquete que excluye
`noble`, no.

### Tests for User Story 3

- [X] T030 [P] [US3] En `internal/config/config_test.go`: `site.derivatives` válido se carga en
  orden; falla con `site.derivatives[i]: la suite "x" no está en suites`, con `name` o `version`
  vacíos o con saltos de línea, y con una pareja nombre + versión repetida; un bloque ausente o
  vacío es válido.
- [X] T031 [P] [US3] En `internal/site/model_test.go`: `derivatives` se exporta en el orden de la
  configuración con `label` = `name + " " + version`, y se omite si no hay.
- [X] T032 [P] [US3] En `site/internal/render/derivatives_test.go`, `TestDerivatives`: con
  derivadas en el fixture, la portada nombra cada una con su suite; el paso 1 de la guía tiene la
  tabla derivada → suite; la página de un paquete en `noble` nombra Linux Mint 22 en esa fila y en
  `operatingSystem`, y la de uno que excluye `noble` no (SC-005); toda meta descripción sigue ≤170
  caracteres; `llms.txt` tiene `## Derivatives`; ningún texto contiene "Kali"; sin `derivatives`
  en el modelo, las páginas no cambian respecto de la 1.1.0 salvo lo de US1 y US2.

### Implementation for User Story 3

- [X] T033 [US3] En `internal/config/config.go`: `Derivative{Name, Version, Suite string}` con tags
  YAML, `Site.Derivatives []Derivative` (`yaml:"derivatives"`) y su validación en `Site.validate`
  según data-model §2.
- [X] T034 [US3] En `internal/site/model.go`: `Model.Derivatives []Derivative`
  (`json:"derivatives,omitempty"`) con `name`, `version`, `suite`, `label`, llenado desde
  `cfg.Site.Derivatives`. Agregar una derivada a la configuración de `testdata/project` y regenerar
  los fixtures (como T023) y copiarlos a `site/testdata/site/`.
- [X] T035 [P] [US3] En `site/internal/model/model.go`: `Model.Derivatives []Derivative` y
  `DerivativesOf(m, suite)`.
- [X] T036 [US3] Plantillas: nota de derivadas bajo la elección de versión en
  `site/internal/render/templates/index.html`; tabla derivada → suite en el paso 1 de
  `site/internal/render/templates/guide.html`; en `site/internal/render/templates/package.html`,
  bajo cada suite donde la versión actual está disponible, las derivadas basadas en ella. Siempre
  como "se basa en" (FR-016). Claves `derived_note`, `derived_title`, `derived_col`,
  `derived_based` en `site/internal/render/i18n/en.yaml` y `es.yaml`.
- [X] T037 [US3] SEO en `site/internal/render/seo.go`: `operatingSystem` de `packageSEO` suma las
  etiquetas de las derivadas disponibles; la meta descripción suma `seo_derived` ("; también Linux
  Mint y Pop!_OS") con los nombres sin versión y sin repetir, solo si el total queda ≤170
  caracteres; `llms` agrega `## Derivatives`.
- [ ] T038 [US3] En `packages/config/debfactory.yaml`, en la rama del PR de herramienta (T041):
  `site.derivatives` con Linux Mint 22 → `noble`, LMDE 6 → `bookworm`, LMDE 7 → `trixie`,
  Pop!_OS 24.04 → `noble` y Pop!_OS 26.04 → `resolute`, con un comentario en español: se nombran
  en el sitio, no se compilan ni se prueban aparte.

**Checkpoint**: las tres historias funcionan juntas con el fixture.

---

## Phase 6: Polish & Cross-Cutting Concerns

- [X] T039 [P] Actualizar `specs/011-site-app/contracts/site-data.md` con los dos campos nuevos y
  `category` reservado (enlazando a `specs/015-site-catalog/contracts/site-data.md`), y
  `docs/operacion-ci.md` § 7 (sitio): derivadas en `site.derivatives`, categorías en el
  manifiesto, el orden de releases de esta fase.
- [X] T040 Validar con el quickstart: `just check` y `just site-serve` en `site/` (buscador con y
  sin JavaScript, `?q=`, catálogo, categorías, derivadas); `just check` en debfactory; el sitio con
  el `site.json` publicado (sin categorías) se genera sin errores.
- [ ] T041 Entregar en orden (contracts/site-data.md):
  1. PR en `site/`; tras integrarlo, tag firmado `v1.2.0` y `just site-install 1.2.0` (lo corre el
     mantenedor).
  2. PR en debfactory (esta rama, con el spec); tras integrarlo, `just tool-install` (mantenedor).
  3. PR en `packages/` con `debfactory.version`, T029 y T038, con commit firmado; sin
     `rebuild-all`. Tras integrarlo, comprobar en línea `/packages/`, las 12 categorías y las
     derivadas en una página de paquete.

---

## Dependencies & Execution Order

- **Phase 1 → Phase 2** → historias.
- **US1** depende de T003 y T004; no necesita debfactory ni `packages`.
  - T005, T006 y T007 antes de su implementación.
  - T008 → T009 → T011; T010 → T008; T013 después de T008 y T009; T012, T014 y T015 en paralelo
    con T013.
- **US2** depende de US1 (reutiliza `pkgrow`, el catálogo y `searchText`) y de T002.
  - debfactory: T016 → T019 → T020 → T021 → T022 → T023.
  - sitio: T018 → T024 → T025 → T026 → T027 → T028; T024 y T025 pueden empezar con un fixture
    hecho a mano antes de T023.
  - T029 va con T041.
- **US3** depende de la fase 2; en el sitio, de US1 para la portada. Es independiente de US2.
  - debfactory: T030 → T033; T031 → T034.
  - sitio: T032 → T035 → T036 → T037.
  - T038 va con T041.
- **Polish**: T039 en cualquier momento tras US3; T040 antes de T041.

## Parallel Example

```text
# Fase 2:
T002 (debfactory: ReservedNames)  T003 (site: ReservedNames)  T004 (site: bigFixture)
# Pruebas de US1:
T005 (catalog_test)  T006 (search markup)  T007 (budget 150)
# US2, debfactory y sitio a la vez:
T016 → T019 … (debfactory)   T024, T025 (site: modelo y traducciones)
# US3:
T030 (config)  T031 (export)  T035 (site model)
```

## Implementation Strategy

1. **MVP**: fases 1–3 (US1). La portada compacta, el buscador y `/packages/` funcionan con el
   `site.json` de hoy, y podrían salir solos en un release del sitio.
2. **US2 y US3** se implementan después en las mismas ramas. Se entregan juntas (T041) para hacer
   un solo release de cada repositorio y un solo PR en `packages`.
3. **Polish** y entrega en el orden del contrato: sitio, debfactory, `packages`.
