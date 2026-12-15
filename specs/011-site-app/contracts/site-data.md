# Contrato: archivo de datos del sitio

Es la única interfaz entre debfactory y `opentepache-site`. Lo que no está aquí no forma parte del
contrato y puede cambiar sin aviso.

## Ubicación y escritura

- **Ruta**: `<data>/site/site.json`.
- **Escribe solo debfactory**, con `<data>/lock` tomado, mediante un temporal en el mismo
  directorio y `rename` atómico (data-model §1).
- **Antes de escribir**, debfactory verifica el modelo contra los índices `Packages` de la
  generación vigente (`site.Verify`, fase 006).

## Formato (`schema: 1`)

Es el tipo `Model` de specs/006-repo-website/data-model.md §1, serializado con `encoding/json`.
Campos de primer nivel:

| Campo | Tipo | Significado |
|---|---|---|
| `schema` | int | versión de este contrato; hoy `1` |
| `name` | string | nombre que muestra el sitio (`site.name`) |
| `url` | string | URL pública del repositorio y del sitio |
| `source` | string | repositorio de paquetes en GitHub (pie) |
| `serial` | int | serial de la generación descrita |
| `updated` | string | `YYYY-MM-DD` UTC de la publicación más reciente |
| `repo` | objeto | suites, componente, arquitecturas y keyring (fase 006) |
| `commands` | objeto | órdenes de instalación por suite (fase 006) |
| `packages` | lista | paquetes con textos `en`/`es`, versiones, suites, exclusiones y `provenance_file` (bytes en base64); desde la fase 015, `categories` (opcional) |
| `derivatives` | lista, opcional | desde la fase 015: distribuciones derivadas (`name`, `version`, `suite`, `label`) de `site.derivatives` |

Los dos campos de la fase 015 son un cambio compatible; su detalle está en
[specs/015-site-catalog/contracts/site-data.md](../../015-site-catalog/contracts/site-data.md).

**Nombres reservados**: ningún `packages[].name` puede coincidir con una ruta de primer nivel del
sitio (`assets`, `es`, `guide` y, desde la fase 015, `category`, por `/packages/category/`).
debfactory lo garantiza con `manifest.ReservedNames`, y la aplicación lo vuelve a
comprobar con su propia copia de la lista. Si la lista cambia en uno de los dos repositorios, el
otro se actualiza en el mismo ciclo de cambios.

## Versionado

- **Cambio compatible**: agregar un campo opcional, que la aplicación ignora si no lo conoce. No
  sube `schema`.
- **Cambio incompatible**: quitar o renombrar un campo, o cambiar su tipo o su significado. Sube
  `schema`. El orden de los releases es: primero la aplicación del sitio, que acepta el `schema`
  nuevo y el viejo; después debfactory, que escribe el nuevo.
- La aplicación MUST rechazar un `schema` que no conoce. Termina con el código 5 y el mensaje
  `site.json: schema N no soportado (esta versión entiende: 1)`.

## Pruebas del contrato

- **debfactory**: una prueba exporta el modelo de `testdata/project` y lo compara con el fixture
  `testdata/site/site.json`. El fixture es nuevo en esta fase y se regenera con `go test
  -update`.
- **Repositorio del sitio**: tiene una copia de ese fixture, y sus pruebas generan el sitio a
  partir de él.
- **Prueba de paridad** (SC-004, solo durante la migración): el árbol de la aplicación y el de
  `debfactory site build` son iguales, salvo la meta `generator` y el pie.
