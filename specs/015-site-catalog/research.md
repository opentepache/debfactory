# Research: Catálogo del sitio con buscador, categorías y derivadas

Fecha: 2026-12-15. Los datos de tamaño salen del sitio generado con el `site.json` publicado
(serial vigente, 43 paquetes) y opentepache-site 1.1.0.

## D1. Campo `categories` del manifiesto: obligatorio, uno o más valores

- **Decisión**: `categories` es una lista **obligatoria** de uno o más identificadores de la lista
  cerrada (D2), sin repetidos. El orden no importa: el sitio las muestra en el orden de la lista
  cerrada.
- **Motivo**: SC-004 pide que el 100 % de los paquetes tenga categoría, y con un campo opcional
  un paquete nuevo podría entrar sin ella y quedar fuera de toda página de categoría sin que nada
  falle. Obligatorio, el gate 1 (validación del manifiesto) lo garantiza siempre (principio I).
  El mantenedor pidió que un paquete pueda tener varias (p. ej. k9s es de contenedores y una
  interfaz de terminal), así que no hay máximo.
- **Transición**: como el schema rechaza propiedades desconocidas (`additionalProperties: false`)
  y el campo es obligatorio, la herramienta nueva y los 43 manifiestos llenos llegan a `packages`
  en **el mismo PR** que sube `debfactory.version`. El job `verify` de ese PR valida los
  manifiestos con la herramienta nueva. No hay ventana en la que `main` tenga manifiestos sin el
  campo y una herramienta que lo exija.
- **Alternativas**: opcional con "Otros" en el sitio (deja pasar paquetes sin categoría, contra
  SC-004); un máximo de dos (descartado por el mantenedor).

## D2. La lista cerrada: 12 categorías

Identificadores estables en inglés (aparecen en el manifiesto y en las URL), nombres y
descripciones traducidos en el sitio. El reparto de los 43 paquetes, con el resumen de cada
manifiesto, deja al menos dos paquetes en cada una:

| Id | Nombre (en / es) | Paquetes |
|---|---|---|
| `terminal` | Terminals & multiplexers / Terminales y multiplexores | ghostty, zellij |
| `shell` | Shell & prompt / Shell y línea de órdenes | atuin, chezmoi, fzf, just, shfmt, starship, zoxide |
| `editors` | Editors / Editores | bob, fresh-editor, neovim, zls |
| `tui` | Terminal UIs / Interfaces de terminal | btop, k9s, lazydocker, lazygit, lazysql, superfile, yazi |
| `files` | Files & search / Archivos y búsqueda | croc, du-dust, fd-find, fzf, ripgrep, superfile, yazi |
| `git` | Git & version control / Git y control de versiones | act, difftastic, gitleaks, jujutsu, lazygit |
| `ci` | CI & GitHub Actions / CI y GitHub Actions | act, actionlint |
| `containers` | Containers & Kubernetes / Contenedores y Kubernetes | dive, k3d, k9s, lazydocker, stern |
| `programming` | Programming tools / Herramientas de programación | actionlint, aqua, buf, difftastic, fnm, golangci-lint, hyperfine, just, lazysql, ruff, shfmt, uv, zig, zls |
| `system` | System & monitoring / Sistema y monitoreo | btop, du-dust, hyperfine |
| `web` | Web & network / Web y red | croc, hugo, xh |
| `security` | Security & secrets / Seguridad y secretos | gitleaks, sops |

- **Motivo**: son los grupos por los que se buscan estas herramientas ("terminal file manager",
  "kubernetes tui", "python package manager"). `tui` y `files` se solapan a propósito: un gestor de
  archivos de terminal se busca por los dos lados.
- **Dónde vive**: `manifest.Categories` en Go y el `enum` del schema; una prueba comprueba que son
  la misma lista en los dos sentidos (como `ReservedNames`, `TestParseReserved`). La aplicación del
  sitio tiene las traducciones (D8). Agregar una categoría es un cambio de debfactory y de la
  aplicación del sitio en el mismo ciclo, primero el sitio.
- **Alternativas**: secciones de Debian (`utils`, `devel`: poco descriptivas para el visitante);
  categorías de freedesktop (pensadas para aplicaciones gráficas); `databases` aparte (un solo
  paquete, lazysql, que entra en `tui` y `programming`).
- El reparto exacto se revisa en el PR de `packages`; esta tabla es la propuesta (principio X:
  la IA propone, el mantenedor decide).

## D3. Derivadas en la configuración, bajo `site`

- **Decisión**: un bloque `site.derivatives` en `config/debfactory.yaml` de `packages`, con
  `name`, `version` y `suite` por derivada. La carga falla si la suite no está en `suites` o si se
  repite la pareja nombre y versión. debfactory las exporta en `site.json` (D7).
- **Lista inicial** (comprobada el 2026-12-15):

  | Derivada | Suite | Estado |
  |---|---|---|
  | Linux Mint 22 | `noble` | estable (22.x sobre Ubuntu 24.04) |
  | LMDE 6 | `bookworm` | estable |
  | LMDE 7 | `trixie` | estable desde octubre de 2025 |
  | Pop!_OS 24.04 | `noble` | estable |
  | Pop!_OS 26.04 | `resolute` | estable desde noviembre de 2026 |

  Linux Mint 23 (sobre Ubuntu 26.04, `resolute`) sigue en desarrollo; se agrega con un PR de
  configuración cuando salga, sin cambiar código.
- **Motivo**: las derivadas solo cambian lo que el sitio dice, no lo que se construye ni se prueba.
  Ponerlas bajo `site` lo deja claro y evita confundirlas con `suites`, que la constitución
  (Alcance) obliga a probar en contenedor. Con la configuración, agregar una es un PR, igual que
  una suite (FR-004, historia 3, escenario 4).
- **Detección**: no cambia. El bloque `detect` ya toma `UBUNTU_CODENAME` (Linux Mint, Pop!_OS) y
  `DEBIAN_CODENAME` (LMDE) antes que `VERSION_CODENAME`. Kali declara `kali-rolling` sin
  `DEBIAN_CODENAME` y sigue recibiendo el mensaje de distribución no soportada (FR-017).
- **Alternativas**: un campo `derivatives` en cada suite (mezcla lo que se prueba con lo que solo
  se nombra); inferirlas en el código del sitio (contra FR-004).

## D4. Presupuesto de 100 KB: la portada deja el ItemList al catálogo

- **Medición** (sitio de hoy, 43 paquetes): portada en inglés 34,1 KB, de los que la tabla ocupa
  11,1 KB (258 B por paquete) y el JSON-LD 5,2 KB (121 B por paquete). CSS 9,8 KB y JS 2,1 KB.
- **Proyección con 150 paquetes** si cada fila suma el resumen (≈60 B) y los datos del buscador
  (≈60 B) y se conserva el ItemList: ≈18 KB + 150 × 500 B ≈ 93 KB, más el CSS ≈ 104 KB. No cabe
  (FR-018).
- **Decisión**:
  - El `ItemList` del catálogo sale de la portada y pasa a `/packages/` (CollectionPage). La
    portada conserva `Organization` y `WebSite`.
  - La fila de la portada lleva nombre, resumen, versión y disponibilidad; la fecha y las
    arquitecturas salen de la portada (siguen en la página del paquete, que es donde la
    constitución pide mostrar las arquitecturas, Alcance).
  - El texto que usa el buscador va en un solo atributo por fila, ya normalizado (sin acentos, en
    minúsculas) y sin repetir lo que la fila ya muestra: solo los nombres de las categorías en los
    dos idiomas y el resumen en inglés en la página en español.
  - Proyección: ≈17 KB + 150 × 380 B ≈ 74 KB, más CSS y JS ≈ 88 KB.
- Una prueba genera el sitio con un fixture de 150 paquetes y comprueba el límite en la portada,
  el catálogo y la página de la categoría más grande (SC-006).
- **Alternativas**: paginar la portada (contra la decisión de mostrar todo); un índice JSON aparte
  para el buscador (una descarga más y dos fuentes de verdad; no hace falta con el presupuesto
  de arriba).

## D5. Buscador: mejora progresiva en `site.js`

- **Decisión**: un `<input type="search">` con `<label>`, dentro de un `<form role="search">`
  cuyo envío no recarga la página. Viene con el atributo `hidden` en el HTML y `site.js` lo
  muestra, como los botones de copiar: sin JavaScript no aparece y la lista completa está en el
  HTML (FR-009, SC-007).
- Filtra en cada pulsación ocultando filas: compara el texto normalizado de la consulta
  (`normalize("NFD")`, sin marcas diacríticas, en minúsculas) con el nombre, el resumen y el
  atributo de categorías de cada fila. Varias palabras deben coincidir todas.
- Una región `aria-live="polite"` anuncia "N paquetes" (o "ningún paquete" con el enlace a la
  solicitud, escenario 2 de la historia 1) después de una breve pausa, no en cada tecla.
- `?q=` en la URL rellena el buscador al cargar, para compartir una búsqueda; el buscador no
  escribe en la URL.
- **Motivo**: cero dependencias (FR-008) y unos 1,5 KB más de JS. El mismo script sirve a la
  portada y al catálogo.
- **Alternativas**: `<details>` por categoría sin JS (no busca por texto); bibliotecas de búsqueda
  difusa (dependencia externa, contra FR-008).

## D6. Páginas nuevas y rutas

- `/packages/` y `/es/packages/`: el catálogo. Cada paquete una sola vez, con sus categorías como
  enlaces; un índice de categorías con su número de paquetes; el buscador. JSON-LD
  `CollectionPage` con un `ItemList` (cada elemento con nombre y URL) y `BreadcrumbList`.
- `/packages/category/<id>/` y `/es/packages/category/<id>/`: una por categoría con al menos un
  paquete publicado (escenario 3 de la historia 2). Título "Terminal UIs for Debian and Ubuntu
  (.deb)" / "Interfaces de terminal para Debian y Ubuntu (.deb)", la descripción traducida de la
  categoría, la lista de sus paquetes (la misma fila compacta, sin buscador) y enlaces a las demás
  categorías. JSON-LD `CollectionPage` con `ItemList` y `BreadcrumbList` (portada → paquetes →
  categoría).
- `category` se agrega a `ReservedNames` en los dos repositorios (FR-006): un paquete con ese
  nombre pisaría `/packages/category/`.
- Las dos rutas entran al sitemap; la fecha del catálogo es `updated`, y la de cada categoría la
  publicación más reciente de sus paquetes.
- La portada enlaza al catálogo junto a la tabla; el menú cambia "paquetes" para llevar a
  `/packages/`.
- La página de cada paquete muestra sus categorías como enlaces en la ficha lateral.
- `llms.txt` agrega las categorías a cada paquete y una sección con el enlace de cada categoría.

## D7. Contrato `site.json`: dos campos opcionales

- `packages[].categories`: lista de identificadores, en el orden de la lista cerrada.
- `derivatives`: lista de primer nivel con `name`, `version`, `suite` y `label` ("Linux Mint 22").
- **Cambio compatible** (contrato `site-data`, Versionado): no sube `schema`. La aplicación del
  sitio ya ignora campos que no conoce (`encoding/json` sin `DisallowUnknownFields`) y, sin ellos,
  genera el sitio sin páginas de categoría y sin derivadas (caso límite del spec).
- **Orden de releases**: primero la aplicación del sitio (acepta los campos y sabe traducir las
  categorías), después debfactory. Si una categoría llega sin traducción, el sitio usa el
  identificador como nombre y lo avisa en el log, sin fallar la publicación (el paso `site` no debe
  romperse por un texto).

## D8. Traducciones y SEO de las categorías y derivadas

- Claves nuevas en `en.yaml` y `es.yaml`: `cat_<id>` (nombre), `cat_<id>_desc` (una frase para la
  meta descripción y la cabecera de la página), y las del catálogo y el buscador. La prueba de
  idiomas ya exige las mismas claves en los dos.
- **Página del paquete**:
  - `operatingSystem` del `SoftwareApplication` suma las derivadas disponibles ("…, Ubuntu
    26.04, Linux Mint 22, Pop!_OS 24.04, Pop!_OS 26.04").
  - La meta descripción nombra las derivadas sin versión ("…y Ubuntu 24.04–26.10; también Linux
    Mint y Pop!_OS…") solo si cabe en 170 caracteres; si no, las omite (la prueba actual de longitud
    sigue).
  - La tabla de disponibilidad agrega, bajo cada suite, las derivadas basadas en ella ("Linux
    Mint 22, Pop!_OS 24.04 se basan en esta versión"). Un paquete que excluye la suite no las
    nombra (SC-005).
- **Portada**: el selector de versión y la nota de derivadas nombran las configuradas con su
  suite; la guía (paso 1) agrega una tabla "derivada → suite".
- **Título del paquete**: no cambia ("Instalar X en Debian y Ubuntu (.deb)"); con las derivadas
  no cabría en ~60 caracteres.
- Se presentan siempre como "basada en" su suite (FR-016).

## D9. Qué no cambia

- La detección y los bloques por suite (`commands.go`).
- La construcción, las pruebas, la firma y la publicación: categorías y derivadas no tocan ningún
  `.deb` ni índice. El PR de herramienta en `packages` no necesita `rebuild-all`.
- Las rutas de las páginas de paquete y de procedencia.

## Riesgos

- **Manifiestos de prueba de debfactory**: con el campo obligatorio, los manifiestos válidos de
  `testdata/` (proyecto, fixtures, ejemplos) necesitan `categories`. Los inválidos también, para
  que sigan fallando por el motivo que prueban y no por la falta del campo.
- **Reparto discutible**: un paquete mal categorizado solo se ve en el sitio; se corrige con un PR
  en `packages`, sin release de la herramienta.
