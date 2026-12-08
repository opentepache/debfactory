# Contrato: hosting del sitio

## Sin cambios en esta fase (research D7)

El sitio sigue en el bucket `debfactory-apt` (destino `r2`), junto al repositorio APT, con las
mismas credenciales de rclone de `dfpub` y la misma regla de reescritura de Cloudflare. El dominio,
las URLs y el costo de hosting no cambian.

## Rutas del repositorio APT (FR-016a)

La aplicación del sitio nunca genera, sube ni borra estas rutas:

| Ruta | Motivo |
|---|---|
| `dists/…` | índices firmados |
| `pool/…` | paquetes |
| todas las rutas de `files` en `<data>/public/gen-N.json` de la generación vigente | incluye `debfactory.gpg` y cualquier archivo nuevo de la raíz |

Como la lista sale de la generación vigente, un archivo nuevo en la raíz queda protegido sin
cambiar la aplicación (research D7).

## Archivos de la raíz que nunca se borran (FR-016c)

| Ruta | Quién la escribe | La aplicación |
|---|---|---|
| `favicon.ico`, `apple-touch-icon.png`, `robots.txt` | el sitio | la genera y la actualiza; nunca la borra |
| `googlef57dfebf1575ae7f.html` | el mantenedor, a mano | ni la genera, ni la sobrescribe, ni la borra |
| `BingSiteAuth.xml` | el mantenedor, a mano | ni la genera, ni la sobrescribe, ni la borra |

Los dos archivos de verificación están en `keep` de `config.yaml` (data-model §4). Un archivo de
verificación nuevo se agrega ahí, sin release. debfactory tampoco los borra: su borrado diferido
solo alcanza rutas de su propio registro del repositorio.

## Comprobaciones de `debfactory ci doctor` (`SiteChecks`)

| Comprobación | Pasa si |
|---|---|
| sitio en `https://apt.opentepache.org/` | 200, como hoy |
| iconos y `robots.txt` | `favicon.ico`, `apple-touch-icon.png` y `robots.txt` responden 200 (los de `keep` los comprueba la propia aplicación al subir; contracts/cli.md) |
| temporizador del sitio | el último disparo de `opentepache-site.service` terminó en `success` (aviso si nunca corrió) |
| versión del sitio | la meta `generator` de la portada coincide con `app_version` del registro de subida (aviso, no error) |

## Mejora futura (fuera de alcance)

Hay un diseño para aislar el sitio en un bucket propio, con un token limitado a ese bucket y un
Worker de Cloudflare que sirva los dos bajo el mismo dominio. Se describe en el historial de esta
spec y en research D7. Se descartó por costo: el Worker es gratis hasta 100 000 peticiones diarias
y después cuesta 5 USD al mes.
