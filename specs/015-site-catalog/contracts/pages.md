# Contrato: páginas, buscador y SEO del catálogo (opentepache-site)

## Rutas

| Ruta | Existe si | Canónica | `hreflang` | Sitemap (`lastmod`) |
|---|---|---|---|---|
| `/packages/`, `/es/packages/` | siempre | sí | en ↔ es | `updated` |
| `/packages/category/<id>/`, `/es/…` | la categoría tiene ≥1 paquete publicado | sí | en ↔ es | publicación más reciente de sus paquetes |

Ninguna ruta pisa `dists/`, `pool/`, los archivos de la generación ni páginas existentes.

## Títulos y descripciones

| Página | `<title>` (en) | Meta descripción (en) |
|---|---|---|
| Catálogo | `All packages: recent free software for Debian and Ubuntu \| OpenTepache` | `N signed .deb packages … by category …` (≤170 caracteres) |
| Categoría | `<Category> for Debian and Ubuntu (.deb) \| OpenTepache` | `cat_<id>_desc` + número de paquetes (≤170) |

En español, con las claves equivalentes. Toda meta descripción MUST medir ≤170 caracteres (la
prueba existente se amplía a las páginas nuevas).

## Buscador

- Marcado: `<form role="search" hidden>` con `<label for="q">` y `<input id="q" type="search">`;
  una región `<p aria-live="polite">` para el número de resultados.
- Sin JavaScript: `hidden` queda, la lista completa está en el HTML.
- Con JavaScript (`site.js`):
  - quita `hidden`; si la URL trae `?q=`, lo pone en el campo y filtra;
  - por cada consulta, normaliza (NFD, sin diacríticos, minúsculas), parte en palabras y muestra
    solo las filas donde todas aparecen en nombre + resumen + `data-q`;
  - anuncia "N packages" / "N paquetes", o el texto de ningún resultado con el enlace de solicitar
    un paquete, tras ~300 ms sin escribir;
  - Escape vacía el campo y muestra todo.
- Sin peticiones de red, sin bibliotecas.

## Derivadas

- Portada: bajo la elección de versión, "Linux Mint 22 and Pop!_OS 24.04 use Ubuntu 24.04
  (noble); LMDE 7 uses Debian 13 (trixie); …" a partir de `derivatives`.
- Guía, paso 1: tabla derivada → suite.
- Página del paquete: en la fila de cada suite donde está disponible, las derivadas basadas en ella;
  `operatingSystem` del JSON-LD las suma; la meta descripción las nombra sin versión si caben.
- Siempre como "basada en" (FR-016); Kali no aparece.

## `llms.txt`

- Cada paquete: `Categories: TUI, Containers & Kubernetes.`
- Sección `## Categories` con el enlace de cada categoría con paquetes.
- Sección `## Derivatives` con "Linux Mint 22 → noble", etc.

## Límites

- Cada página < 100 KB con su CSS (y su JS), con el fixture de hoy y con uno de 150 paquetes.
- Las páginas nuevas pasan `checkPage` (un solo `h1`, encabezados en orden, sin `on*`, JSON-LD
  válido, enlaces internos que existen).
