# Data Model: Estadísticas de descargas por paquete

## 1. Configuración: `/srv/debfactory/stats/config.yaml`

Dueño root, legible para `dfpub`. Sin el archivo, la función está apagada (FR-025).

```yaml
schema: 1
provider: cloudflare          # única Source de esta fase
zone: <id de la zona>
host: apt.opentepache.org
clients:                      # patrones de programas que cuentan como APT (research D2)
  - "Debian APT-HTTP/%"
  - "Debian Apt-Cacher-NG/%"
backup: "r2:<bucket privado>" # opcional (research D6)
```

Reglas: `zone` con 32 hexadecimales; `host` sin esquema ni ruta; `clients` con al menos un patrón que
no empiece por `%`; `backup` distinto de todos los `destinations` públicos. El token no va aquí.

## 2. Día: `<data>/stats/days/AAAA-MM-DD.json`

```json
{
  "schema": 1,
  "day": "2026-12-26",
  "status": "complete",
  "filtered": true,
  "estimated": false,
  "collected_at": "2026-12-27T07:00:12Z",
  "downloads": [
    {"package": "hugo", "version": "0.172.3-0~tepache1", "arch": "amd64", "apt": 12, "other": 3}
  ],
  "unknown": 0
}
```

| Campo | Regla |
|---|---|
| `status` | `complete` o `no_data` (el hosting ya no tiene el día; sin `downloads`) |
| `filtered` | `false` si el hosting no permitió separar APT; entonces `apt` es 0 y todo va en `other` |
| `estimated` | `true` si alguna fila vino de un muestreo |
| `downloads` | una fila por paquete, versión y arquitectura; ordenada; sin filas en cero |
| `other` | total menos `apt`; nunca negativo (con muestreo se recorta a 0) |
| `unknown` | descargas de rutas sin atribuir, con y sin APT |
| `attribution` | versión de las reglas de atribución; falta en los días anteriores a la 2 |

En nivel 2, `version` incluye el sufijo de la suite (`…+deb13`). En nivel 1, el mismo `.deb` sirve
para todas las suites: cuenta una vez y no se sabe en cuál se instaló.

**Transiciones**: pendiente → `complete` | `no_data`. Ambos son finales: su archivo no se vuelve a
escribir. La única excepción a no volver a pedirlos es la corrección de research D9: un día sin
`attribution` y con desconocidas se pide una vez más y el resultado se guarda en
`AAAA-MM-DD.fix.json`, que lo reemplaza al leer.

**Días pendientes**: desde `start` hasta el último día terminado hace 6 horas o más, sin archivo.
`start` es el día más antiguo que el hosting conservaba en la primera recogida y se guarda en
`<data>/stats/meta.json` (`{"schema": 1, "start": "…"}`).

## 3. Índice de atribución (en memoria)

sha256, y en nivel 2 también el nombre del `.deb` → paquete, versión, arquitectura; se construye de `<data>/ci/audit.jsonl`. El nombre de la
ruta MUST coincidir con el de la auditoría; si no, es «desconocida».

## 4. Totales públicos: `<data>/stats/public.json` (segunda entrega)

Formato en [contracts/public.md](contracts/public.md). Se calcula siempre de los días:

- `since`: el primer día `complete` con `filtered: true`;
- total del repositorio: suma de `apt` de todos los días filtrados, con paquetes retirados;
- total por paquete: igual, solo de los que llegan a 100.

Los días `no_data` y los no filtrados no suman. Como los días son finales, un total no puede bajar
(FR-020).

## 5. Informe (en memoria)

Periodo, totales y comparación. La comparación solo existe si el periodo anterior tiene todos sus
días recogidos desde `start` (historia 2, escenario 5). Un día es un «pico» si un paquete supera 10
veces su mediana diaria del periodo y 100 descargas.
