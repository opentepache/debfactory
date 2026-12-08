# Data Model: Sitio web como aplicación propia

## §1. Archivo de datos del sitio (`<data>/site/site.json`)

Es el modelo del sitio de la fase 006 (specs/006-repo-website/data-model.md §1) **sin cambios de
formato**. Lo que cambia es quién lo escribe, dónde y cuándo.

| Aspecto | Regla |
|---|---|
| Ruta | `<data>/site/site.json`, permisos 0644, dueño `dfpub` |
| Formato | JSON del tipo `Model` de debfactory; `schema: 1` |
| Contenido | `name`, `url`, `source`, `serial`, `updated`, `repo`, `commands` y `packages[]` (cada versión con `provenance_file` embebido, en base64 por ser `[]byte`) |
| Escribe | debfactory (`site export`, y la etapa `site` del flujo) |
| Lee | solo la aplicación del sitio |
| Cuándo | tras cada publicación, retiro, refresco o acción `site`, y a mano con `site export` |
| Atomicidad | temporal en `<data>/site/` + `rename`, con `<data>/lock` tomado |
| Verificación | antes de escribir, `site.Verify` contra los índices de la generación vigente; si falla, no se escribe y la etapa `site` falla |

**Invariantes**:
1. `serial` es el de la generación vigente en el momento de escribir.
2. Un `schema` distinto de los que conoce la aplicación es un error de lectura, nunca un sitio
   parcial.
3. Cada nombre de paquete cumple la lista de nombres reservados del contrato
   (contracts/site-data.md).

## §2. Serial de la generación vigente

Es lo único que la aplicación lee de la generación (research D3 y D7):

- `<data>/public/current` es un enlace simbólico a `gen-N`;
- `<data>/public/gen-N.json` tiene los campos `serial` (para compararlo con `site.json`) y `files`
  (las rutas del repositorio, que la aplicación nunca genera, sube ni borra; FR-016a).

Si `current` no existe, no hay nada publicado: la aplicación termina con el código 0 y lo dice.
Si existe y su serial no coincide con `site.json`, termina con el código 4 (contracts/cli.md).

## §3. Instalación de la aplicación en la PC

```text
/srv/debfactory/site/
├── releases/
│   ├── 1.0.0/opentepache-site      # root:root 0755, verificado (research D6)
│   └── 1.1.0/opentepache-site
├── current -> releases/1.1.0       # lo que usan el flujo y el temporizador
└── config.yaml                     # dfpub 0600 (§4)
```

La aplicación usa la configuración de rclone de `dfpub` (`~/.config/rclone/rclone.conf`), la misma
que usa debfactory para el destino `r2` (research D7).

**Transiciones**: `just site-install V` crea `releases/V`. Solo si la verificación pasa, mueve
`current` de forma atómica: crea un enlace temporal y hace `rename`. Las versiones anteriores
quedan en `releases/` para volver atrás.

## §4. Configuración de la aplicación (`/srv/debfactory/site/config.yaml`)

Vive en la PC, no en `packages`, para que cambiarla no requiera PR (FR-002). La aplicación
rechaza claves desconocidas.

```yaml
data: /srv/debfactory/data          # <data>; también --data
destinations:
  r2:                               # mismo nombre que en repo.destinations: comparte el registro
    remote: "r2:debfactory-apt"     # mismo remote que el repositorio (research D7)
    public_url: "https://apt.opentepache.org"
default: r2                         # destino de `publish` sin --dest
keep:                               # nunca se borran ni se generan (FR-016c); se suben a mano
  - googlef57dfebf1575ae7f.html     # verificación de Google Search Console
  - BingSiteAuth.xml                # verificación de Bing Webmaster Tools
cache_control:
  immutable: "public, max-age=31536000, immutable"   # assets/ con hash
  mutable: "public, max-age=60"                      # páginas
```

Además de `keep`, el código protege siempre `favicon.ico`, `apple-touch-icon.png` y `robots.txt`:
los genera y los actualiza, pero nunca los borra, aunque una versión deje de generarlos.

El límite de 100 KB por página sigue siendo una constante del código (`MaxPageBytes`), como en la
fase 006; no es configurable.

El nombre del destino (`r2`) MUST ser el mismo que en `repo.destinations` de `packages`, porque el
registro de subida se llama por el destino (§5). Así la aplicación continúa el borrado diferido
del generador interno sin saltos.

## §5. Registro de subida (`<data>/sync/<dest>.site.json`)

Es el registro de la fase 006 (`SiteRecord`), ahora propiedad de la aplicación, con dos campos
nuevos:

| Campo | Nuevo | Uso |
|---|---|---|
| `schema` | no | versión del formato del registro |
| `serial` | no | serial del último sitio subido |
| `digest` | no | digest del árbol subido; igual al nuevo → "sin cambios" |
| `files` | no | ruta → sha256 de lo subido |
| `previous_files` | no | lo de la subida anterior, para el borrado diferido |
| `pending` | no | borrados calculados aún sin hacer |
| `time` | no | fecha de la subida |
| `app_version` | sí | versión de `opentepache-site` que lo subió (FR-018) |
| `data_schema` | sí | `schema` del `site.json` usado |

Los campos nuevos son opcionales al leer, así que el registro que dejó el generador interno sigue
siendo válido: la aplicación lo continúa tal cual.

**Invariante (FR-016a)**: ninguna ruta de `files`, `previous_files` ni `pending` puede ser una ruta
del repositorio (bajo `dists/` o `pool/`, o presente en `files` de `gen-N.json`). Si aparece alguna, la aplicación falla sin subir ni borrar nada.

**Invariante (FR-016c)**: la lista de borrados nunca contiene una ruta protegida (las tres del
código y las de `keep`). Si el cálculo la produce, se quita de la lista y se avisa en el log.

## §6. Estados del sitio durante la migración (research D8)

| Paso | Quién genera y sube | Destino y registro |
|---|---|---|
| 1–2 | debfactory (generador interno) | `r2`, `r2.site.json` |
| 3 | debfactory en el flujo; la aplicación en pruebas manuales (`--dry-run` y `publish`) | iguales |
| 4 | la aplicación (flujo y temporizador) | iguales |
| 5 | la aplicación; debfactory sin generador | iguales |
