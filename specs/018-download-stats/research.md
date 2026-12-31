# Research: Estadísticas de descargas por paquete

Fuentes: documentación de Cloudflare (GraphQL Analytics API: límites, nodo `settings`, intervalos de
confianza y ejemplos de `httpRequestsAdaptiveGroups`), consultada el 2026-12-27, y el código de este
repositorio.

## D1. De dónde salen los totales

**Decisión**: la API de analíticas de Cloudflare, conjunto `httpRequestsAdaptiveGroups`, detrás de
una interfaz `Source` con dos métodos: límites y totales por ruta de un intervalo. El proveedor, la
zona y el host van en la configuración.

**Motivo**: el conjunto está en todos los planes, conserva al menos 31 días y agrupa por ruta. No
hay nada que instalar en el camino de `apt`.

**Alternativas**: un Worker que cuente cada petición (otra pieza que puede romper `apt`, atada al
proveedor); registros completos (de pago, y traen IP); `popcon` (requiere instalar un programa en
cada equipo).

## D2. Separar APT de lo demás sin leer quién descarga

**Decisión**: dos consultas por día, con las mismas condiciones: host del repositorio, método GET,
estado 200 y ruta `/pool/%.deb`. La primera añade un filtro por programa (`userAgent_like`) con la
lista `clients` de la configuración; la segunda no. «Otros» es la resta. Por defecto:

- `Debian APT-HTTP/%`: apt, y lo que usa su biblioteca (aptitude, PackageKit), en Debian y Ubuntu;
- `Debian Apt-Cacher-NG/%`: el proxy de caché. Una descarga suya puede servir a varios equipos.

El programa es solo un filtro: nunca se pide como columna, así que la respuesta no lo trae (FR-011).
Tampoco se piden IP, país ni hora.

**Confirmado con la zona real (2026-12-28, T008)**: `dimensions_userAgent` está en `availableFields`
y el filtro funciona, así que FR-009 no bloquea la segunda entrega. En los cuatro días de muestra, casi
todo lo que se baja no es APT: 1 de 1, 1 de 84, 0 de 5 y 0 de 10. Si el campo faltara (otro plan u
otro hosting), `Limits` lo dice, solo se hace la segunda consulta y el día queda «sin filtrar».

**Alternativas**: pedir el programa como columna y clasificar en la PC (trae texto por petición que
no necesitamos); excluir una lista de bots (nunca está completa).

## D3. Límites, muestreo y días completos

**Decisión**:

- Antes de recoger se lee el nodo `settings`: `enabled`, `availableFields`, `maxPageSize`,
  `maxDuration` y `notOlderThan`. Nada de eso se codifica.
- Un día se pide entero. Si la respuesta llena `maxPageSize`, el intervalo se parte en dos y se
  suman las mitades; nunca se guarda una respuesta truncada.
- `avg.sampleInterval` mayor que 1 en alguna fila marca el día como estimado (FR-010).
- Un día se recoge cuando han pasado 6 horas desde que terminó, para que el hosting ya tenga todo.
- Un día completo no se vuelve a pedir. Con muestreo, dos consultas del mismo día podrían dar
  números distintos; no repetirlas garantiza FR-003 y SC-002.

**Límites reales de la zona (2026-12-28)**: conserva 31 días (`notOlderThan` 2678400 s), admite
consultas de hasta 30 días y 10 000 filas. Los días recientes llegan sin muestreo (intervalo 1); el
de hace 29 días, con intervalo 10: una sola petición registrada cuenta como 10. Recoger cada día da
números exactos; el historial inicial y los huecos recuperados tarde serán estimados.

**Alternativas**: volver a pedir los últimos días y reemplazarlos (totales que cambian y podrían
bajar, contra FR-020).

## D4. De la ruta al paquete, versión y arquitectura

**Decisión**: la ruta es `pool/main/<letra>/<paquete>/<sha256>.deb` en nivel 1 y
`…/<paquete>_<versión>_<arch>.deb` en nivel 2, donde APT pide «~» y «+» codificados (`%7e`, `%2b`). El
sha256, o el nombre, se busca en
`<data>/ci/audit.jsonl`, que registra cada publicación desde la primera y no pierde las versiones
purgadas ni los paquetes retirados (FR-002). Si no está, la descarga es «desconocida».

**Motivo**: `state.yaml` solo tiene las versiones conservadas. La auditoría es de solo agregar y ya
está en la PC, legible para `dfpub`.

**Comprobado**: las entradas de nivel 1 traen `debs` (arquitectura → sha256) y las de nivel 2,
`builds` con la versión y los `debs` de cada suite; las ampliaciones (`extend`) traen los nuevos.

## D5. Dónde se guarda

**Decisión**: un archivo JSON por día en `<data>/stats/days/`, escrito con un temporal y `rename`.
La existencia del archivo es la marca de «recogido».

**Motivo**: un día completo o nada (FR-005) sale gratis, repetir no duplica y se puede leer a mano.

**Alternativas**: SQLite (dependencia nueva para cientos de filas); un solo archivo acumulado (un
fallo lo daña entero); el repositorio `packages` (es público, y el detalle no se publica: FR-019).

## D6. Copia de respaldo

**Hallazgo**: hoy no hay una copia automática de `<data>` fuera de la PC. El estado y la auditoría se
recuperan de git, y los `.deb` del hosting; el historial de descargas no estaría en ningún otro sitio.

**Decisión**: después de recoger, `rclone copy` de `<data>/stats/days` a un destino configurado
(`backup`), pensado para un bucket **privado** distinto del público. Sin destino, la recogida
funciona y avisa en cada ejecución de que no hay copia. Nunca borra en el destino.

**Motivo**: cumple FR-023 con la herramienta que ya se usa y solo operaciones S3.

**Alternativas**: el bucket público con un nombre difícil de adivinar (sería público); copia manual
a los USB de la llave (depende de acordarse).

## D7. Quién ejecuta y cómo se avisa

**Decisión**: `debfactory-stats.timer`, diario a las 07:00 UTC, `Persistent=true`. El servicio corre
como `dfpub` y recibe el token con `LoadCredential` desde `/etc/credstore/debfactory-stats`
(root, 600). No tiene token de GitHub. El aviso lo da `ci main` y `ci refresh`, que ya abren issues:
si el día pendiente más antiguo tiene más de 3 días, abren uno; al ponerse al día, lo cierran.

**Margen**: `refresh` corre cada semana, así que el atraso se ve como mucho a los 10 días. Con 31
días de conservación quedan 21, más de los 7 de FR-007.

**Detalle**: el servicio necesita una versión de la herramienta sin depender de un checkout.
`just tool-install` moverá el enlace `/srv/debfactory/tools/current` a la que acaba de instalar, igual
que hace `site-install`. El runner sigue usando la versión fijada en `debfactory.version`.

**Alternativas**: un paso dentro de `main` o `refresh` (la recogida dependería de que haya
publicaciones y pondría el token en el runner).

## D8. Totales públicos (segunda entrega)

**Decisión**: `stats collect` escribe `<data>/stats/public.json` con solo lo publicable
([contracts/public.md](contracts/public.md)). `opentepache-site` lo lee al regenerar, cada 6 horas.

**Motivo**: `site.json` solo se exporta al publicar, exige `<data>/lock` y se publica entero en la
raíz del sitio. Un archivo aparte se actualiza cada día sin tocarlo y deja a la vista qué sale.
Aplicar el mínimo de 100 en debfactory evita que un número menor llegue al sitio.

**Alternativas**: campos nuevos en `site.json` (totales viejos entre publicaciones).

## D9. Corregir los días guardados sin los nombres de nivel 2

**Contexto (2026-12-31)**: hasta esta fecha solo se reconocían las rutas con sha256, así que todas las
descargas de paquetes de nivel 2 quedaron como «desconocidas». De ellas solo se guardó la cantidad.

**Decisión**: `collect` vuelve a pedir, una sola vez, los días guardados con las reglas anteriores que
tengan desconocidas y que el hosting conserve. Agrega los `.deb` que faltaban y no cambia lo ya
contado, aunque el muestreo dé otra cifra: ningún total baja (FR-020) ni se suma dos veces (FR-003).
La corrección va en `days/AAAA-MM-DD.fix.json`, que se lee en lugar del original; el original y su
copia no se tocan. Los días que el hosting ya no tiene se quedan como estaban.

**Alternativas**: borrar los días y recogerlos de nuevo (cambia cifras ya contadas y pierde los que
salieron de la retención); una orden manual (cada día de espera se pierde el más antiguo).
