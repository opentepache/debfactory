# Feature Specification: Catálogo del sitio con buscador, categorías y derivadas

**Feature Branch**: `015-site-catalog`

**Created**: 2026-12-15

**Status**: Draft

**Input**: User description: "Catálogo del sitio con buscador, categorías y derivadas, con el SEO
como prioridad. Abarca debfactory (manifiesto, site.json), opentepache/site (páginas) y
opentepache/packages (llenar las categorías). Portada con la lista completa más compacta y un
buscador; página aparte del catálogo con buscador y categorías; una lista propia cerrada de
categorías en el schema del manifiesto, con una página indexable por categoría; las derivadas
(Linux Mint, LMDE, Pop!_OS) nombradas en el sitio desde la configuración, sin suites ni
compilaciones nuevas; Kali queda fuera. Cada página bajo 100 KB con CSS, sin dependencias JS
externas, accesible y con las mismas claves en los dos idiomas."

## Contexto

El repositorio publica 43 paquetes y la portada los muestra en una sola tabla de cinco columnas.
Encontrar un programa exige recorrerla entera, y la tabla no dice para qué sirve cada uno. Los
buscadores web solo tienen la portada y una página por paquete: no hay una página que responda a
búsquedas por tipo de programa ("emuladores de terminal para Debian") ni por distribución
derivada ("instalar lazygit en Linux Mint"), aunque los paquetes ya funcionan en Linux Mint,
LMDE y Pop!_OS, porque la detección de la portada lee `UBUNTU_CODENAME` y `DEBIAN_CODENAME` de
`/etc/os-release`.

Las páginas las genera opentepache-site (fase 011) a partir de `site.json`, que exporta
debfactory. Los manifiestos viven en opentepache/packages.

## Clarifications

### Session 2026-12-15

- Q: ¿De dónde salen las categorías? → A: de una lista propia y cerrada, definida en el schema
  del manifiesto; cada manifiesto declara una o más. No se usan las secciones de Debian ni las
  categorías de freedesktop.
- Q: ¿Cuántas categorías puede tener un paquete? → A: una o más; un paquete puede estar en varias
  (p. ej. un cliente de Kubernetes de terminal en "contenedores y Kubernetes" y en "terminal").
- Q: ¿Se incluye Kali entre las derivadas? → A: no. Kali queda fuera por decisión del mantenedor.
- Q: ¿Qué muestra la portada? → A: la lista completa de paquetes, más compacta y con buscador.
  Además hay una página aparte con todo el catálogo.
- Q: ¿Cada categoría tiene su propia página indexable? → A: sí, una por categoría y por idioma.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Encontrar un paquete con el buscador (Priority: P1)

Un visitante llega a la portada o a la página del catálogo y escribe parte del nombre o de lo que
busca ("git", "terminal", "kubernetes"). La lista se reduce a los paquetes que coinciden por
nombre, resumen o categoría, y el visitante abre el que le interesa. Sin JavaScript, ve la lista
completa y puede usar la búsqueda del navegador.

**Why this priority**: es el problema de hoy. Con 43 paquetes, y más en camino, recorrer la tabla
ya cuesta, y es lo primero que hace quien llega.

**Independent Test**: con el sitio generado desde el fixture, escribir un término en el buscador
de la portada y comprobar que solo quedan los paquetes que coinciden, que se anuncia el número de
resultados y que, sin JavaScript, la lista completa está en el HTML.

**Acceptance Scenarios**:

1. **Given** la portada con todos los paquetes, **When** el visitante escribe "git", **Then**
   quedan visibles solo los paquetes cuyo nombre, resumen o categoría contienen "git" (sin
   distinguir mayúsculas ni acentos), y un lector de pantalla anuncia cuántos quedan.
2. **Given** un término que no coincide con nada, **When** el visitante lo escribe, **Then** la
   lista queda vacía con un mensaje que lo dice y enlaza a la solicitud de paquetes.
3. **Given** un navegador sin JavaScript, **When** carga la portada, **Then** ve la lista completa
   y el buscador no aparece o no estorba.
4. **Given** la portada, **When** se compara con la de hoy, **Then** cada paquete ocupa menos alto
   y la lista sigue mostrando nombre, resumen, versión y disponibilidad.

---

### User Story 2 - Explorar por categoría (Priority: P2)

Un visitante quiere ver qué hay de un tipo ("editores", "contenedores y Kubernetes"). Desde la
portada, el catálogo o la página de un paquete, sigue el enlace de una categoría y llega a su
página: un título y una descripción propios y la lista de sus paquetes. Un buscador web que
recibe la búsqueda "terminal emulator debian deb" puede llevarlo directo a esa página.

**Why this priority**: da contexto a la lista y abre las búsquedas por tipo de programa, que hoy
no llegan al sitio. Necesita el dato de categoría en los manifiestos, así que depende de los tres
repositorios.

**Independent Test**: con un fixture en el que cada paquete tiene categorías, generar el sitio y
comprobar que existe una página por categoría y por idioma, con sus paquetes, su título, su
descripción, sus datos estructurados y su entrada en el sitemap.

**Acceptance Scenarios**:

1. **Given** un manifiesto con la categoría `terminal`, **When** se publica, **Then** el paquete
   aparece en la página de esa categoría en los dos idiomas, y su página enlaza a ella.
2. **Given** un manifiesto con una categoría que no está en la lista cerrada, **When** se valida,
   **Then** la validación falla nombrando el valor y la lista admitida.
3. **Given** una categoría sin paquetes publicados, **When** se genera el sitio, **Then** no se
   genera su página ni aparece en el sitemap ni en los enlaces.
4. **Given** la página del catálogo, **When** el visitante la abre, **Then** ve todos los paquetes
   una sola vez, cada uno con sus categorías, un índice de categorías que lleva a la página de
   cada una y el mismo buscador de la portada.

---

### User Story 3 - Saber que funciona en mi derivada (Priority: P3)

Un usuario de Linux Mint, LMDE o Pop!_OS busca cómo instalar un programa en su distribución. El
sitio nombra su distribución, dice en qué versión de Ubuntu o Debian se basa y qué paquetes le
sirven, y el bloque de detección lo configura sin que tenga que elegir nada.

**Why this priority**: los paquetes ya funcionan en esas derivadas; falta decirlo donde lo leen
las personas y los buscadores web. No requiere suites ni compilaciones nuevas.

**Independent Test**: con una configuración que declara Linux Mint 22 basada en `noble`, generar
el sitio y comprobar que la portada, la guía y la página de un paquete disponible en `noble`
nombran Linux Mint 22, y que los datos estructurados lo incluyen.

**Acceptance Scenarios**:

1. **Given** la configuración declara "Linux Mint 22" basada en `noble`, **When** se genera la
   página de un paquete publicado en `noble`, **Then** su disponibilidad indica que funciona en
   Linux Mint 22 y su descripción para buscadores la menciona.
2. **Given** un paquete que excluye `noble`, **When** se genera su página, **Then** no menciona
   Linux Mint 22 como disponible.
3. **Given** un usuario de Kali, **When** usa la detección, **Then** el comportamiento es el de
   hoy: el bloque dice que su distribución no está soportada y no agrega el repositorio.
4. **Given** el mantenedor agrega una derivada a la configuración, **When** se vuelve a generar el
   sitio, **Then** aparece sin cambiar código en ningún repositorio.

---

### Edge Cases

- Un paquete sin categoría (si el campo resulta opcional, o un paquete antiguo en `site.json`): se
  lista en el catálogo bajo "Otros" y no aparece en ninguna página de categoría.
- Un paquete llamado como el segmento de ruta de las categorías (`category`) pisaría
  `/packages/category/`: la validación del manifiesto lo impide (nombres reservados en debfactory
  y en la aplicación del sitio, cambiados en el mismo ciclo).
- Una derivada declarada sobre una suite que ya no está en la configuración: la carga de la
  configuración falla nombrando la derivada y la suite.
- Una derivada basada en la suite comodín (`sid`) o en testing: se admite solo si la configuración
  lo declara; no se infiere.
- `site.json` de una versión anterior de debfactory, sin categorías ni derivadas: la aplicación
  del sitio lo sigue generando sin páginas de categoría y sin menciones de derivadas.
- El catálogo crece: con 150 paquetes, la portada y el catálogo siguen bajo 100 KB con CSS.
- Búsqueda con acentos o mayúsculas ("Edición", "GIT"): coincide igual que sin ellos.

## Requirements *(mandatory)*

### Functional Requirements

**Manifiesto y datos (debfactory, packages)**

- **FR-001**: El schema del manifiesto MUST admitir un campo de categorías con uno o más valores
  de una lista cerrada de entre 8 y 12 categorías. Un valor fuera de la lista o repetido MUST
  fallar la validación nombrando el problema. Un paquete con varias categorías aparece en la
  página de cada una.
- **FR-002**: La lista de categorías MUST vivir en un solo lugar de debfactory (el schema y su
  validación usan la misma). Agregar una categoría es un cambio de debfactory y de la aplicación
  del sitio en el mismo ciclo, igual que los nombres reservados.
- **FR-003**: debfactory MUST exportar en `site.json` las categorías de cada paquete y las
  derivadas configuradas, como campos opcionales (cambio compatible del contrato `site-data`, sin
  subir `schema`).
- **FR-004**: La configuración del repositorio de paquetes MUST poder declarar derivadas: nombre
  legible, versión y la suite configurada en la que se basan. La carga MUST fallar si la suite no
  existe. Declarar derivadas no agrega suites, compilaciones ni pruebas.
- **FR-005**: Los 43 manifiestos de opentepache/packages MUST declarar sus categorías en el mismo
  ciclo en que la herramienta lo admite. Si el campo es obligatorio, la versión de la herramienta
  que lo exige MUST llegar a `packages` junto con los manifiestos ya llenos.
- **FR-006**: El segmento de ruta de las páginas de categoría (`category`, en
  `/packages/category/<categoría>/`) MUST reservarse como nombre de paquete en debfactory y en la
  aplicación del sitio, en el mismo ciclo. Los identificadores de categoría no chocan con paquetes
  porque viven bajo ese segmento.

**Portada y catálogo (opentepache/site)**

- **FR-007**: La portada MUST seguir listando todos los paquetes publicados, en una presentación
  más compacta que la actual: nombre (con enlace), resumen corto, versión y disponibilidad; las
  arquitecturas y la fecha pasan a la página del paquete o a una forma abreviada.
- **FR-008**: La portada y el catálogo MUST tener un buscador que filtre la lista por nombre,
  resumen y categoría, en el cliente, sin peticiones a servicios externos ni bibliotecas de
  terceros, sin distinguir mayúsculas ni acentos.
- **FR-009**: El buscador MUST ser una mejora progresiva: sin JavaScript, la lista completa está
  en el HTML y nada queda oculto ni roto.
- **FR-010**: El buscador MUST ser accesible: con etiqueta visible o asociada, operable con
  teclado y con el número de resultados anunciado a lectores de pantalla.
- **FR-011**: MUST existir una página de catálogo por idioma (`/packages/` y `/es/packages/`) con
  todos los paquetes (cada uno una sola vez, con sus categorías), un índice de categorías con
  enlace a la página de cada una y su número de paquetes, el buscador, título y meta descripción
  propios,
  datos estructurados de colección con la lista de paquetes, ruta de navegación (breadcrumb) y
  entrada en el sitemap.
- **FR-012**: MUST existir una página por categoría con al menos un paquete publicado y por idioma
  (`/packages/category/<categoría>/`), con título y meta descripción propios que nombren la
  categoría, Debian y Ubuntu; datos estructurados de lista; breadcrumb hasta el catálogo; entrada
  en el sitemap y enlaces desde el catálogo y desde la página de cada paquete de esa categoría.
- **FR-013**: Los nombres y descripciones de las categorías MUST estar traducidos en los dos
  idiomas, con las mismas claves.

**Derivadas (opentepache/site)**

- **FR-014**: El sitio MUST nombrar las derivadas configuradas con la versión en que se basan: en
  la portada (junto a la elección de versión), en la guía (paso 1) y en la disponibilidad de cada
  paquete publicado en esa suite base.
- **FR-015**: Los datos estructurados y la meta descripción de cada paquete MUST incluir las
  derivadas en las que está disponible, sin superar los límites de longitud de las descripciones.
- **FR-016**: El sitio MUST presentar las derivadas como "basadas en" su suite, no como suites
  probadas por separado.
- **FR-017**: Kali Linux MUST NOT aparecer como derivada ni detectarse; el bloque de detección no
  cambia su comportamiento con Kali.

**Generales**

- **FR-018**: Cada página generada MUST seguir pesando menos de 100 KB con su CSS, con el catálogo
  de hoy y con uno de 150 paquetes.
- **FR-019**: Todas las páginas nuevas MUST tener su versión en los dos idiomas, enlace canónico,
  enlaces `hreflang` entre idiomas, imagen Open Graph y entrada en `llms.txt` cuando aporte.
- **FR-020**: Las páginas nuevas MUST NOT pisar las rutas del repositorio APT ni las de páginas
  existentes.

### Key Entities

- **Categoría**: identificador estable en inglés (p. ej. `terminal`), nombre y descripción
  traducidos, y su página. Un paquete tiene una o más.
- **Derivada**: distribución basada en una suite configurada (p. ej. Linux Mint 22 → `noble`, LMDE
  7 → `trixie`, Pop!_OS 24.04 → `noble`), con nombre legible y versión. No es una suite: no se
  compila ni se prueba por separado.
- **Catálogo**: el conjunto de paquetes publicados con sus categorías, presentado en la portada,
  en la página del catálogo y en las páginas de categoría.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un visitante encuentra un paquete conocido escribiendo como máximo tres letras de su
  nombre o de su tipo, sin desplazarse por la lista.
- **SC-002**: La portada con 43 paquetes ocupa al menos un 30 % menos de alto que la actual en una
  pantalla de escritorio.
- **SC-003**: El sitio publica una página indexable por cada categoría con paquetes y por idioma,
  y todas están en el sitemap.
- **SC-004**: El 100 % de los paquetes publicados declaran al menos una categoría al cerrar la
  fase.
- **SC-005**: La página de cada paquete disponible en una suite base nombra las derivadas
  configuradas sobre esa suite, y la de un paquete que la excluye no las nombra (0 casos falsos en
  las pruebas).
- **SC-006**: Ninguna página generada supera 100 KB con su CSS, con el catálogo actual y con uno
  de 150 paquetes.
- **SC-007**: Sin JavaScript, la portada y el catálogo muestran el 100 % de los paquetes.

## Assumptions

- Las derivadas iniciales son Linux Mint 22 (→ `noble`), LMDE 6 (→ `bookworm`), LMDE 7
  (→ `trixie`) y Pop!_OS 24.04 (→ `noble`); el plan confirma las versiones vigentes. Las versiones
  de Linux Mint basadas en Ubuntu 26.04 se agregan cuando existan.
- La lista inicial de categorías, a confirmar en el plan con el reparto real de los 43 paquetes:
  terminal (emuladores y multiplexores), editores, desarrollo (lenguajes, gestores de versiones,
  LSP), git, contenedores y Kubernetes, shell y prompt, archivos y búsqueda, red y HTTP, sistema y
  monitoreo, bases de datos.
- La detección del bloque "agregar el repositorio" ya cubre Linux Mint, LMDE y Pop!_OS y no cambia
  en esta fase.
- Si el campo de categorías es obligatorio u opcional se decide en el plan; en ambos casos todos
  los manifiestos de `packages` lo llenan en esta fase.
- Las páginas de paquete conservan su ruta actual (`/packages/<nombre>/`).
- El buscador usa los datos que ya están en la página; no hay índice aparte que descargar, salvo
  que el plan muestre que hace falta para el límite de 100 KB.
