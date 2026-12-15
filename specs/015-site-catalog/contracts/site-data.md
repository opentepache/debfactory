# Contrato: cambios en `site.json` (fase 015)

Amplía [specs/011-site-app/contracts/site-data.md](../../011-site-app/contracts/site-data.md).
Es un **cambio compatible**: dos campos opcionales y un nombre reservado más; `schema` sigue en
`1`.

## Campos nuevos

| Campo | Tipo | Significado |
|---|---|---|
| `derivatives` | lista, opcional | derivadas nombradas en el sitio (`site.derivatives` de la configuración), en su orden |
| `derivatives[].name` | string | "Linux Mint" |
| `derivatives[].version` | string | "22" |
| `derivatives[].suite` | string | una de `repo.suites[].name` |
| `derivatives[].label` | string | `name` + " " + `version` |
| `packages[].categories` | lista de string, opcional | identificadores de la lista cerrada, en su orden; ausente si el paquete no tiene manifiesto |

## Garantías de debfactory

- Cada `derivatives[].suite` existe en `repo.suites`.
- Cada valor de `packages[].categories` está en `manifest.Categories`, sin repetidos.
- Ningún `packages[].name` es `assets`, `es`, `guide` ni `category`.

## Comportamiento de la aplicación del sitio

- Sin `derivatives` ni `categories` (un `site.json` anterior): genera el sitio como en la 1.1.0,
  más el catálogo sin índice de categorías y sin páginas de categoría.
- Con una categoría que no conoce: la muestra con su identificador como nombre, al final del
  orden, y avisa en el log; no falla.
- Con un paquete llamado `category`: falla como con cualquier nombre reservado.

## Orden de releases

1. opentepache-site con las páginas nuevas, las traducciones y `category` reservado.
2. debfactory con el campo del manifiesto, la configuración y la exportación.
3. En `packages`, un solo PR: `debfactory.version`, `categories` en los 43 manifiestos y
   `site.derivatives` en la configuración.

Cualquier otro orden deja un paso `site` que funciona, pero con menos datos, salvo uno: la
herramienta nueva en `packages` sin los manifiestos llenos, que el job `verify` rechaza.
