# Contrato: campos nuevos de site.json

Amplía [specs/011-site-app/contracts/site-data.md](../../011-site-app/contracts/site-data.md). Todos
son opcionales; `schema` sigue en `1`.

## `packages[].contents`

De la versión actual, en la primera arquitectura y suite donde está.

| Campo | Tipo | Significado |
|---|---|---|
| `arch` | string | arquitectura de los tamaños |
| `commands` | lista | nombres en `usr/bin`, `usr/sbin` o `usr/games` |
| `completions` | lista | `bash`, `fish`, `zsh`, en ese orden |
| `man_pages` | int | páginas de manual |
| `depends` | lista | nombres de los paquetes de `Depends`, sin versión; las alternativas, `a \| b` |
| `download` | int | bytes del `.deb` |
| `installed` | int | KiB instalados |

## `packages[].distro` y `distro_checked`

`distro` es un objeto suite → `{"package": "yq-go", "version": "4.54.1"}`. Una suite consultada que
no aparece no incluye el programa. `version` vacía: lo incluye con una numeración propia.
`distro_checked` (primer nivel) es un objeto distribución → `YYYY-MM-DD` de su última consulta
correcta; sin fecha, no hay datos de esa distribución y la página no afirma nada.

## `<data>/site/distro.json`

Lo escribe `debfactory site distro` de forma atómica y lo lee `site export`:

```json
{"schema": 1,
 "checked": {"debian": "2026-12-29"},
 "packages": {"yq": {"sid": {"package": "yq-go", "version": "4.54.1"}}}}
```

Si falta o no se puede leer, `site export` avisa y sigue sin esos campos.
