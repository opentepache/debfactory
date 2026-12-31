# Contrato: `debfactory stats`

Opciones comunes: `--config F` (por defecto `/srv/debfactory/stats/config.yaml`) y `--data DIR` (por
defecto `$DEBFACTORY_DATA`).

| Orden | Qué hace |
|---|---|
| `stats collect` | Recoge los días pendientes, del más antiguo al más nuevo, y copia el historial |
| `stats report [--days N] [--json]` | Informe del repositorio; `N` por defecto 30 |
| `stats report --package P [--days N] [--json]` | Detalle de un paquete por versión y arquitectura |
| `stats check` | Muestra los límites de la zona y si se puede separar APT; no guarda nada |

`report` no usa la red ni el token.

## Token

`collect` y `check` lo leen de `$CREDENTIALS_DIRECTORY/token` (systemd) o del archivo que indique
`--token-file`. No hay opción ni variable con el valor del token. Permiso: «Zone Analytics: Read» en
una sola zona. Nunca aparece en la salida ni en un error (`internal/redact`).

## Códigos de salida

| Código | Significado |
|---|---|
| 0 | Bien, también si no había nada pendiente |
| 1 | Falló una consulta o la copia. Los días ya guardados se conservan |
| 2 | Uso o configuración no válidos |

Sin archivo de configuración, `collect` termina con 0 y una línea: `stats: sin configurar`.

## Salida de `collect`

```text
stats: 2026-12-25: 214 descargas con APT, 31 de otros, 0 desconocidas
stats: 2026-12-26: 198 descargas con APT, 25 de otros, 0 desconocidas (estimado)
stats: 2 días recogidos, 0 sin datos, 0 pendientes; copia al día
```

Si corrige días guardados antes de reconocer los nombres de nivel 2:

```text
stats: 2026-12-17: corregido: 6 descargas con APT y 1 de otros eran desconocidas; quedan 1
stats: 12 días corregidos
```

## Reintentos

Red, 408, 429 y 5xx: 4 intentos por consulta. Una respuesta 200 con `errors` es un fallo y no se
repite. Un día fallido queda pendiente y se sigue con el siguiente.

## Aviso de atraso (`ci main` y `ci refresh`)

Issue con etapa `stats` si el día pendiente más antiguo tiene más de 3 días. El issue dice la fecha y
cuántos días faltan, nunca cifras de descargas: el repositorio es público. Sin `<data>/stats`, no se
comprueba nada. Un error al comprobarlo solo se escribe en el log.
