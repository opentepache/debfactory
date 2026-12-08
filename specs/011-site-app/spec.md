# Feature Specification: Sitio web como aplicación propia

**Feature Branch**: `011-site-app`

**Created**: 2026-12-08

**Status**: Draft

**Input**: User description: "Separar la generación del sitio web de OpenTepache en una aplicación
propia, en un repositorio aparte (p. ej. opentepache/site), que se pueda regenerar y publicar sin
depender del CI ni de pull requests. Sigue leyendo sus datos de <data> en la PC de publicación,
sigue integrado en el flujo (tras cada publicación, retiro o refresco el sitio se actualiza solo) y
conserva las garantías actuales del sitio (specs/006-repo-website)."

## Contexto

Hoy el sitio lo genera la propia herramienta (`debfactory site`, fase 006) en la PC de
publicación, al final de cada publicación, retiro o refresco, o con la acción manual `site` del
workflow de `packages`. Para cambiar solo una página hay que sacar un release de debfactory, subir
`debfactory.version` en `packages` con un PR firmado y esperar o lanzar el workflow. El sitio no
puede evolucionar ni regenerarse sin pasar por ese ciclo.

## Clarifications

### Session 2026-12-08

- Q: ¿La aplicación del sitio lee los archivos internos de `<data>` y `packages`, o debfactory le
  deja un único archivo de datos del sitio? → A: debfactory escribe en `<data>` un archivo de datos
  del sitio, versionado y verificado contra la generación, en cada publicación, retiro o refresco;
  la aplicación solo lee ese archivo y las procedencias que referencia.
- Q: ¿Cómo ejecuta el flujo la aplicación del sitio y quién abre y cierra el issue `site`? → A:
  al terminar cada publicación, retiro o refresco, debfactory ejecuta la aplicación instalada en la
  PC con el bloqueo de publicación tomado, y es debfactory quien abre o cierra el issue `site` según
  el resultado; las ejecuciones manuales y del temporizador toman el mismo bloqueo pero no tocan
  issues (la aplicación del sitio no tiene token de GitHub). *Precisado en el análisis*: el
  bloqueo de publicación lo toma la propia aplicación; debfactory mantiene tomado el bloqueo del
  flujo, para que ninguna otra ejecución del flujo empiece en medio (FR-009).
- Q: ¿Cómo llega una versión nueva de la aplicación del sitio a la PC? → A: el mantenedor la
  instala con una orden (sin versión, el último release) que verifica la atestación del release
  antes de reemplazar la anterior; hasta entonces sigue la versión instalada. No hay
  actualización automática.
- Q: ¿Con qué credenciales sube el sitio la aplicación, si hoy comparte bucket y credenciales con
  el repositorio APT? → A: por ahora el sitio sigue en el mismo bucket y la aplicación usa las
  mismas credenciales de rclone (decisión del mantenedor por costo: un bucket propio exige un
  Worker de Cloudflare, gratis hasta 100 000 peticiones diarias y de pago después). El
  aislamiento con bucket propio queda como mejora futura si el tráfico y el presupuesto lo
  permiten.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Regenerar y subir el sitio a mano, sin CI (Priority: P1)

El mantenedor, conectado a la PC de publicación (también por SSH desde el teléfono), ejecuta una
sola orden que genera el sitio desde la generación vigente del repositorio y lo sube al destino
configurado. No hace falta ningún PR, workflow ni runner de GitHub.

**Why this priority**: es la razón de la fase: reparar o actualizar el sitio cuando el CI no
está disponible, está ocupado o no tiene nada que publicar.

**Independent Test**: con el CI detenido, ejecutar la orden en la PC y comprobar que el sitio en
línea muestra el serial de la generación vigente y que el registro dice qué se subió y qué se
borró.

**Acceptance Scenarios**:

1. **Given** una generación publicada y el sitio en línea atrasado, **When** el mantenedor ejecuta
   la orden en la PC, **Then** el sitio en línea queda al día con esa generación y el resumen
   indica el serial, las páginas subidas y las borradas.
2. **Given** que el sitio en línea ya corresponde a la generación vigente con el mismo contenido,
   **When** el mantenedor ejecuta la orden, **Then** no se sube nada y el resumen lo dice.
3. **Given** cualquier modo de ejecución, **When** el mantenedor pide una vista previa sin
   subir, **Then** obtiene el árbol generado en local y lo que se subiría y borraría, sin tocar
   el destino.

---

### User Story 2 - Cambiar el sitio sin release de debfactory ni PR en packages (Priority: P1)

El mantenedor cambia una plantilla, un texto o un estilo del sitio en el repositorio del sitio,
saca un release de esa aplicación, lo instala en la PC y regenera el sitio. debfactory y
`packages` no cambian.

**Why this priority**: separar el ciclo de vida del sitio del de la herramienta es la otra mitad
del objetivo; sin esto, la aplicación aparte no aporta nada.

**Independent Test**: publicar un release del sitio que solo cambia un texto, instalarlo en la
PC, regenerar, y comprobar que el texto cambió en línea sin commits en debfactory ni en
`packages`.

**Acceptance Scenarios**:

1. **Given** un release nuevo de la aplicación del sitio, **When** el mantenedor ejecuta en la PC
   la orden de instalación (con una versión o, sin ella, el último release), **Then** la orden
   verifica la procedencia del release antes de reemplazar la versión anterior, y la rechaza si no
   verifica dejando la anterior en uso.
2. **Given** un release nuevo que el mantenedor todavía no instaló, **When** corre el flujo o el
   temporizador, **Then** se sigue usando la versión instalada: nada se actualiza solo.
3. **Given** la versión nueva instalada, **When** se regenera el sitio (a mano o por el flujo),
   **Then** las páginas reflejan el cambio y el pie o los metadatos indican qué versión de la
   aplicación las generó.

---

### User Story 3 - El sitio se actualiza solo dentro del flujo de publicación (Priority: P2)

Tras cada publicación, retiro o refresco del repositorio, el sitio se regenera y sube sin
intervención, como hoy. Si falla, el pipeline lo notifica con el issue de fallo `site`, y la
siguiente ejecución exitosa (del flujo o manual) lo cierra.

**Why this priority**: mantiene lo que ya funciona (constitución VIII, sin humanos en el camino
feliz); la separación no puede empeorar la experiencia actual.

**Independent Test**: publicar una versión de un paquete y comprobar que su página aparece en
línea sin acción manual; provocar un fallo de subida y comprobar que se abre el issue `site` y que
la siguiente ejecución exitosa del flujo lo cierra.

**Acceptance Scenarios**:

1. **Given** una publicación exitosa, **When** termina el flujo, **Then** el sitio en línea
   muestra la nueva generación sin acción manual.
2. **Given** que la aplicación del sitio falla o no está instalada, **When** termina una
   publicación, **Then** los paquetes quedan publicados igual, se abre (o comenta) el issue de
   fallo `site` y el flujo no se marca como publicación fallida.
3. **Given** un issue `site` abierto, **When** una ejecución posterior del flujo (publicación,
   retiro, refresco o la acción `site`) regenera el sitio sin error, **Then** debfactory cierra el
   issue. Una regeneración manual exitosa repara el sitio pero deja el issue para esa siguiente
   ejecución.

---

### User Story 4 - Regeneración periódica sin intervención (Priority: P3)

Un temporizador en la PC regenera el sitio cada cierto tiempo, de modo que un sitio que quedó
atrasado (por un fallo o un corte) se repara solo aunque no haya publicaciones.

**Why this priority**: útil pero opcional; las historias 1 y 3 ya cubren la reparación manual y
la actualización normal.

**Independent Test**: dejar el sitio atrasado a propósito y comprobar que, tras el siguiente
disparo del temporizador, está al día sin acción manual.

**Acceptance Scenarios**:

1. **Given** el temporizador activo y el sitio atrasado, **When** se dispara, **Then** el sitio
   queda al día.
2. **Given** el temporizador activo y el sitio al día, **When** se dispara, **Then** no sube nada.

---

### Edge Cases

- **Ejecución simultánea con una publicación**: si el mantenedor o el temporizador regeneran el
  sitio mientras el flujo publica, cambia de generación o retira, la regeneración MUST esperar o
  abstenerse; nunca genera desde una generación a medio cambiar ni sube un sitio de una generación
  que ya no es la vigente.
- **Estado de referencia sin integrar**: el flujo actual puede partir de un PR de estado todavía
  sin integrar. Como el archivo de datos del sitio lo escribe debfactory al publicar, ya refleja el
  estado con que se publicó la generación vigente; la regeneración fuera del flujo no depende del
  checkout de `packages`.
- **Archivo de datos atrasado o ausente**: si el archivo de datos del sitio falta o su serial no
  es el de la generación vigente (por ejemplo, una publicación cortada entre el cambio de
  generación y la exportación), la aplicación MUST fallar sin subir nada y nombrar ambos seriales;
  la siguiente ejecución del flujo lo vuelve a exportar.
- **Sin generación publicada**: si no hay ninguna generación, la orden termina sin error e indica
  que no hay nada que generar.
- **Página que supera el límite de tamaño**: la generación falla antes de subir nada; lo que está
  en línea queda intacto.
- **Paquete retirado del todo**: sus páginas se borran con el borrado diferido actual, nunca antes
  de que las páginas que las enlazaban se hayan actualizado.
- **Versión del contrato de datos incompatible**: si la aplicación del sitio no entiende la forma
  de los datos que dejó debfactory (por ejemplo, tras un cambio en `<data>`), falla con un mensaje
  que nombra ambas versiones, sin generar un sitio parcial.
- **Destino no disponible**: la subida falla, el sitio en línea sigue completo y coherente (orden
  de subida actual) y el siguiente intento lo completa.
- **Aplicación del sitio sin instalar o rota en la PC**: la publicación de paquetes sigue
  funcionando; solo falla la etapa del sitio y se notifica.

## Requirements *(mandatory)*

### Functional Requirements

**Separación**

- **FR-001**: La generación y subida del sitio MUST vivir en una aplicación propia, con su propio
  repositorio, versiones y releases, independiente de debfactory.
- **FR-002**: Un cambio que solo afecta al sitio (plantillas, textos, estilos, traducciones,
  SEO) MUST poder publicarse sin release de debfactory y sin PR en `packages`.
- **FR-003**: debfactory MUST dejar de contener el código que genera las páginas del sitio; solo
  conserva lo necesario para exportar el archivo de datos del sitio y para disparar la regeneración
  dentro del flujo.
- **FR-004**: En cada publicación, retiro o refresco, debfactory MUST escribir en `<data>` un
  **archivo de datos del sitio** con todo lo que el sitio muestra (serial y fecha de la generación,
  estado publicado, paquetes con sus textos e idiomas, versiones, suites y referencias a los
  archivos de procedencia), ya verificado contra la generación vigente. El archivo MUST declarar la
  versión de su formato; un cambio incompatible sube esa versión y la aplicación lo detecta al
  leer (ver casos límite).
- **FR-004a**: La aplicación del sitio MUST leer solo el archivo de datos del sitio (que incluye
  los archivos de procedencia de cada versión) y la descripción de la generación vigente (su
  serial, para detectar un archivo atrasado, y su lista de archivos, para no tocarlos, FR-016a); MUST NOT leer los índices de la generación, `state.yaml`, los manifiestos ni
  la configuración de `packages`.

**Ejecución sin CI**

- **FR-005**: La aplicación MUST poder ejecutarse a mano en la PC de publicación con una sola
  orden que genera y sube el sitio, sin GitHub Actions, sin PR y sin runner.
- **FR-006**: La aplicación MUST ofrecer un modo de vista previa que genera el árbol en local y
  muestra qué subiría y borraría, sin escribir en el destino.
- **FR-007**: La aplicación MUST poder ejecutarse periódicamente con un temporizador de la PC; si
  no hay cambios, no sube nada.
- **FR-008**: Ninguna ejecución (manual, temporizador o flujo) MUST generar desde una generación a
  medio cambiar: todas toman el mismo bloqueo de publicación de la PC que ya usa debfactory, de
  modo que nunca coinciden con una publicación, un retiro o un refresco. Una ejecución manual o del
  temporizador que encuentra el bloqueo tomado termina sin esperar, indicando que hay una
  publicación en curso.

**Integración en el flujo**

- **FR-009**: Al terminar cada publicación, retiro o refresco, debfactory MUST exportar el archivo
  de datos del sitio y ejecutar la aplicación del sitio instalada en la PC, sin intervención del
  mantenedor. Mientras la aplicación corre, debfactory mantiene tomado el bloqueo del flujo, para
  que no empiece otra ejecución del flujo. La aplicación toma el bloqueo de publicación (FR-008).
  Si lo encuentra tomado (por ejemplo, por el temporizador), debfactory reintenta durante un
  tiempo acotado antes de considerarlo un fallo.
- **FR-010**: Un fallo del sitio (incluida la aplicación ausente o rota) MUST NOT revertir ni
  impedir la publicación de paquetes: los paquetes quedan publicados. La ejecución del flujo
  termina con error, como hoy, para que el fallo se vea. debfactory MUST abrir o comentar el issue
  de fallo `site` y cerrarlo en su siguiente ejecución en la que el sitio termine bien
  (publicación, retiro, refresco o la acción `site`). La aplicación del sitio MUST NOT tener
  credenciales de GitHub: las ejecuciones manuales y del temporizador no abren ni cierran issues.
  Un fallo del temporizador MUST quedar visible en la comprobación de salud del CI, y la siguiente
  ejecución del flujo lo vuelve a intentar y lo notifica si persiste.
- **FR-011**: La acción manual `site` del workflow de `packages` MAY mantenerse como atajo, pero
  MUST producir el mismo resultado que la orden manual de la PC.

**Garantías que se conservan (fase 006)**

- **FR-012**: El sitio MUST verificarse contra la generación vigente antes de subir: si los datos
  no coinciden con lo publicado, no se sube nada.
- **FR-013**: Se MUST conservar el límite de tamaño por página, el orden de subida que nunca deja
  páginas enlazando a recursos que faltan y el borrado diferido de páginas.
- **FR-014**: El sitio MUST seguir en inglés y español, funcionando sin JavaScript (el único
  script propio sigue siendo opcional, como en la fase 006) y sin recursos de terceros, y
  con el mismo conjunto de páginas y URLs que hoy (portada, una página por paquete, páginas de
  procedencia por versión, `llms.txt`), salvo cambios decididos en el propio repositorio del
  sitio.
- **FR-015**: El resumen de cada ejecución MUST indicar el serial, las páginas subidas y borradas,
  o que no hubo cambios, como hoy.

**Seguridad**

- **FR-016**: La aplicación del sitio MUST NOT necesitar ni usar la llave de firma ni tokens de
  GitHub. Sube el sitio al mismo destino y con las mismas credenciales de almacenamiento que hoy
  (decisión del clarify, por costo).
- **FR-016a**: Como comparte destino con el repositorio APT, la aplicación MUST NOT subir ni borrar
  ninguna ruta del repositorio: `dists/`, `pool/` ni ningún archivo que figure en la lista de
  archivos de la generación vigente. Rechaza generar esas rutas y solo borra rutas que figuren en
  su propio registro de subida. Así, un archivo nuevo en la raíz de una generación queda protegido
  sin cambiar la aplicación.
- **FR-016b**: El dominio, las URLs públicas y el almacenamiento del sitio y del repositorio APT
  MUST NOT cambiar en esta fase.
- **FR-016c**: La aplicación MUST NOT borrar nunca los archivos de la raíz que deben existir
  siempre, aunque una versión deje de generarlos o no figuren en su registro:
  - `favicon.ico`, `apple-touch-icon.png` y `robots.txt`: los genera el sitio, que MAY
    actualizarlos.
  - los archivos de verificación de buscadores (`googlef57dfebf1575ae7f.html`,
    `BingSiteAuth.xml`): se suben a mano, y la aplicación MUST NOT generarlos, sobrescribirlos ni
    borrarlos.

  La lista MUST poder ampliarse en la PC sin release (por ejemplo, para un archivo de
  verificación nuevo).
- **FR-017**: La aplicación del sitio MUST instalarse en la PC solo con una orden que ejecuta el
  mantenedor, que acepta una versión (sin versión, el último release) y verifica la procedencia del
  release (atestación del repositorio y workflow esperados) antes de reemplazar la versión
  anterior, con el mismo criterio que la instalación de debfactory. Si no verifica, MUST dejar la
  versión anterior en uso. Nada MUST actualizar la aplicación de forma automática.
- **FR-018**: La versión de la aplicación que generó el sitio MUST quedar registrada (en el
  registro de la subida y visible en el sitio) para poder rastrear qué generó cada página.

### Key Entities

- **Aplicación del sitio**: programa con repositorio y releases propios que, desde los datos de
  `<data>`, genera el árbol estático del sitio y lo sube al destino. Tiene versión.
- **Archivo de datos del sitio (contrato)**: archivo que debfactory escribe en `<data>` en cada
  publicación, retiro o refresco, con la versión de su formato, el serial de la generación y todo
  lo que el sitio muestra, ya verificado; es la única entrada de la aplicación del sitio junto con
  los archivos de procedencia que referencia.
- **Generación vigente**: el árbol del repositorio APT publicado y su serial; el sitio siempre se
  genera desde ella.
- **Registro de subida del sitio**: lo último subido a cada destino (archivos, serial, versión de
  la aplicación), base del borrado diferido y de "sin cambios".
- **Issue de fallo `site`**: la notificación existente que se abre al fallar la etapa del sitio y
  se cierra con la siguiente regeneración exitosa.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un cambio de texto del sitio llega a línea en menos de 5 minutos desde que el
  mantenedor instala su release en la PC y regenera, sin ningún commit en debfactory ni en
  `packages`.
- **SC-002**: Con el CI detenido, el mantenedor regenera y sube el sitio con una sola orden en la
  PC, y el sitio en línea queda al día en menos de 5 minutos.
- **SC-003**: Tras una publicación, el sitio en línea muestra la nueva generación en el mismo
  tiempo que hoy (1–2 minutos tras terminar el flujo), sin acción manual.
- **SC-004**: Para la misma generación, la versión inicial de la aplicación del sitio produce las
  mismas páginas que la generación actual de debfactory (mismo conjunto de URLs y mismo contenido
  visible), comprobado antes de retirar el código del sitio de debfactory.
- **SC-005**: Un fallo del sitio nunca deja un paquete sin publicar ni el sitio en línea
  incoherente (páginas enlazando a recursos que faltan): 0 casos en las pruebas de fallo.
- **SC-006**: El código del sitio desaparece de debfactory: ninguna plantilla, estilo ni
  traducción de páginas queda en su repositorio.

## Assumptions

- La aplicación del sitio corre en la PC de publicación como el usuario que hoy publica, con
  acceso de lectura a `<data>` (no necesita el checkout de `packages`); no se plantea ejecutarla en
  otra máquina ni en GitHub (decisión del mantenedor).
- La versión de la aplicación del sitio que corre en la PC la instala el mantenedor desde los
  releases de su repositorio (FR-017); no se fija en `packages`, así que un cambio del sitio no
  requiere PR allí.
- El sitio sigue en el mismo almacenamiento, destino y credenciales que hoy (FR-016b); separar el
  almacenamiento queda para una fase futura, cuando el costo de enrutar dos almacenamientos bajo
  el mismo dominio sea asumible.
- Esta fase no agrega costos de hosting: ni almacenamiento nuevo ni servicios de pago.
- debfactory localiza la aplicación del sitio instalada en la PC por una ruta o nombre
  configurable; los detalles se deciden en el plan.
- El repositorio del sitio usa la misma licencia, idioma de trabajo y convenciones que debfactory.
- Fuera de alcance: rediseño del sitio, páginas nuevas, buscador, almacenamiento propio del sitio,
  cambio de proveedor o de dominio y generar el sitio fuera de la PC.
