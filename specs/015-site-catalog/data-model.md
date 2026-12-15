# Data Model: Catálogo del sitio con buscador, categorías y derivadas

## 1. Manifiesto (`packages/<name>/<name>.yaml`)

Campo nuevo, obligatorio (research D1):

```yaml
categories: [containers, tui]   # uno o más de la lista cerrada; sin repetidos
```

| Regla | Dónde | Mensaje |
|---|---|---|
| Presente y con al menos un valor | schema (`required`, `minItems: 1`) | `categories: obligatorio` / `categories: al menos una categoría` |
| Cada valor en la lista cerrada | schema (`enum`) | `categories: valor "x" no admitido (admitidos: terminal, shell, …)` |
| Sin repetidos | schema (`uniqueItems`) | `categories: valor repetido "x"` |

- **Go**: `manifest.Manifest.Categories []string` (`yaml:"categories"`).
- **Lista cerrada**: `manifest.Categories = []string{"terminal", "shell", "editors", "tui",
  "files", "git", "ci", "containers", "programming", "system", "web", "security"}`. El orden es el
  de presentación en el sitio. Una prueba comprueba que el `enum` del schema es esta misma lista.
- **`manifest.ReservedNames`**: suma `category` (research D6).

## 2. Configuración (`config/debfactory.yaml` de `packages`)

```yaml
site:
  enabled: true
  name: OpenTepache
  app: /srv/debfactory/site/current/opentepache-site
  derivatives:                       # nombradas en el sitio; no se compilan ni se prueban aparte
    - {name: "Linux Mint", version: "22",    suite: noble}
    - {name: "LMDE",       version: "6",     suite: bookworm}
    - {name: "LMDE",       version: "7",     suite: trixie}
    - {name: "Pop!_OS",    version: "24.04", suite: noble}
    - {name: "Pop!_OS",    version: "26.04", suite: resolute}
```

- **Go**: `config.Site.Derivatives []Derivative`, con `Derivative{Name, Version, Suite string}`.
- **Validación** (`Site.validate`, con los errores de carga de siempre):
  - `name` y `version` no vacíos y de una sola línea;
  - `suite` es una de `suites`: si no, `site.derivatives[i]: la suite "x" no está en suites`;
  - la pareja `name` + `version` no se repite;
  - el bloque es opcional y puede estar vacío.
- El orden del bloque es el orden en el sitio.

## 3. `site.json` (contrato `site-data`, `schema: 1`)

Dos campos opcionales (research D7):

```json
{
  "derivatives": [
    {"name": "Linux Mint", "version": "22", "suite": "noble", "label": "Linux Mint 22"}
  ],
  "packages": [
    {"name": "k9s", "categories": ["tui", "containers"], "...": "..."}
  ]
}
```

- `packages[].categories`: los del manifiesto, **ordenados según `manifest.Categories`**; se
  omite (`omitempty`) si el paquete no tiene manifiesto (paquete publicado sin manifiesto, caso
  que hoy ya existe en `loadPackage`).
- `derivatives`: en el orden de la configuración; `label` es `name + " " + version`. Se omite si
  no hay.
- El fixture `testdata/site/site.json` de debfactory se regenera (`go test -update`) y se copia
  al repositorio del sitio.

## 4. Aplicación del sitio (`opentepache-site`)

### Modelo (`internal/model`)

- `Package.Categories []string` (`json:"categories"`).
- `Model.Derivatives []Derivative` con `Name`, `Version`, `Suite`, `Label`.
- `ReservedNames` suma `category`.
- `Categories`: la misma lista cerrada que debfactory, en el mismo orden (copia, como
  `ReservedNames`). Una categoría de `site.json` que no está en la lista se muestra con su
  identificador como nombre, va al final y produce un aviso en el log (research D7).
- Funciones derivadas, calculadas al generar (no se guardan):
  - `CategoryPackages(id) []Package`: los paquetes de una categoría, en el orden del catálogo.
  - `DerivativesOf(suite) []Derivative`: las derivadas basadas en una suite.
  - `Package.Derivatives(m) []Derivative`: las de las suites donde está la versión actual.

### Páginas

| Ruta (y `/es/…`) | Plantilla | Contenido | JSON-LD |
|---|---|---|---|
| `/` | `index.html` | lista completa compacta, buscador, enlace al catálogo, derivadas junto a la elección de versión | `Organization`, `WebSite` (sin `ItemList`) |
| `/packages/` | `catalog.html` | todos los paquetes una vez, con sus categorías; índice de categorías con su número; buscador | `Organization`, `CollectionPage` + `ItemList`, `BreadcrumbList` |
| `/packages/category/<id>/` | `category.html` | descripción de la categoría, sus paquetes (fila compacta), otras categorías | `Organization`, `CollectionPage` + `ItemList`, `BreadcrumbList` |
| `/packages/<name>/` | `package.html` | + categorías en la ficha; derivadas bajo cada suite de la disponibilidad | `operatingSystem` con derivadas |
| `/guide/` | `guide.html` | paso 1: tabla derivada → suite | sin cambios |

### Fila compacta (portada, catálogo y categoría)

| Columna | Contenido |
|---|---|
| Paquete | nombre con enlace y, debajo o al lado, el resumen en el idioma de la página |
| Versión | versión upstream actual |
| Disponible en | lo de hoy (`Available`, `Missing` abreviado) |

Atributo de búsqueda por fila: `data-q` con el texto normalizado que no se ve en la fila (nombres
de sus categorías en los dos idiomas y, en la página en español, el resumen en inglés). El nombre
y el resumen visibles se leen del DOM.

### Traducciones (`i18n/en.yaml`, `i18n/es.yaml`)

- `cat_<id>` y `cat_<id>_desc` para las 12 categorías.
- Catálogo y buscador: `catalog_title`, `catalog_intro`, `catalog_seo_title`, `catalog_seo_desc`,
  `cat_seo_title` (formato con el nombre), `search_label`, `search_placeholder`, `search_count`
  (con `%d`), `search_none`, `see_catalog`, `categories_title`, `col_summary`.
- Derivadas: `derived_note` (formato), `derived_title`, `derived_col`, `seo_derived` (formato para
  la meta descripción).

## 5. Estados y transiciones

No hay estados nuevos. Una categoría aparece en el sitio en cuanto un paquete publicado la declara
y desaparece (página, sitemap y enlaces) cuando ya ningún paquete publicado la tiene.
