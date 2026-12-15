# Quickstart: validar el catálogo, las categorías y las derivadas

## 1. Aplicación del sitio (`~/Develop/site`)

```sh
just check          # incluye las pruebas nuevas: catálogo, categorías, buscador, derivadas, 150 paquetes
just site-serve     # http://127.0.0.1:8080 con el fixture del contrato
```

Comprobar a mano:

- La portada lista todos los paquetes en filas compactas (nombre, resumen, versión,
  disponibilidad) y enlaza a `/packages/`.
- Escribir `git` en el buscador deja solo los paquetes que coinciden; un lector de pantalla (o el
  árbol de accesibilidad del navegador) anuncia el número. `zzz` muestra el mensaje de ningún
  resultado con el enlace para solicitar un paquete. `/?q=kube` llega ya filtrado.
- Con JavaScript desactivado, el buscador no aparece y la lista está completa.
- `/packages/` muestra cada paquete una vez con sus categorías y el índice de categorías.
- `/packages/category/tui/` y `/es/packages/category/tui/` existen; una categoría sin paquetes en
  el fixture no tiene página ni entrada en `sitemap.xml`.
- La página de un paquete en `noble` nombra Linux Mint 22 y Pop!_OS 24.04 bajo esa suite; la de un
  paquete que excluye `noble`, no.
- `sitemap.xml` incluye el catálogo y las categorías; `llms.txt` las categorías y las derivadas.

Con datos reales, en un directorio nuevo:

```sh
D=$(mktemp -d) && curl -fsSL https://apt.opentepache.org/site.json -o "$D/site.json"
bin/opentepache-site preview --in "$D/site.json" --out "$D/out"   # sin categorías: sitio válido sin páginas de categoría
```

## 2. debfactory (`~/Develop/debfactory`)

```sh
go test ./internal/manifest/ ./internal/config/ ./internal/site/
just check
```

- Un manifiesto sin `categories`, con un valor fuera de la lista o repetido falla con el mensaje
  de data-model §1.
- `site.derivatives` con una suite que no existe falla al cargar la configuración.
- El fixture `testdata/site/site.json` trae `categories` y `derivatives`; se regenera con
  `go test ./internal/site/ -update` y se copia a `~/Develop/site/testdata/site/`.
- Un paquete llamado `category` se rechaza.

## 3. `packages` (`~/Develop/packages`), tras los releases

En una rama, con la herramienta nueva instalada (`just tool-install` en debfactory):

```sh
echo <commit> > debfactory.version
# categories en los 43 manifiestos (tabla de research D2) y site.derivatives en config/debfactory.yaml
/srv/debfactory/tools/<commit>/debfactory validate --root .   # o el check del PR
```

- El PR pasa `plan` y `verify`; no se reconstruye nada (sin `rebuild-all`).
- Tras integrar, el paso `site` de `main` sube el sitio. En línea: `/packages/`,
  `/packages/category/<id>/` para las 12 categorías, y Linux Mint, LMDE y Pop!_OS en las páginas
  de paquete.
- `just site-install X.Y.Z` debe haberse hecho antes con la versión del sitio que trae estas
  páginas.
