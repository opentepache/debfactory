# Feature Specification: Páginas de paquete completas y órdenes con aspecto de terminal

**Feature Branch**: `021-package-pages`

**Created**: 2026-12-29

**Status**: Draft

**Input**: User description: "Mejorar la indexación y la utilidad de las páginas de paquete: bloque
de relacionados y tutorial más visible, descripciones en español, versión que trae Debian o Ubuntu
frente a la nuestra, una descripción más larga e ideas de las páginas de paquetes de Debian. Las
siete órdenes de instalación por versión se quedan como están. Donde hay órdenes y su salida, un
diseño de terminal (variante A de las maquetas, siempre oscura)."

## Contexto

Las 77 páginas de paquete se parecen demasiado entre sí: en español, la mitad del texto de una
página típica (54 % de mediana) se repite en las demás, y ninguna tiene la descripción en español.
Los buscadores tienden a no indexar páginas casi iguales, y a quien llega le falta lo que decide si
instala: qué hace el programa, qué orden instala y en qué se diferencia de lo que ya trae su
distribución.

Medido con seis páginas de muestra, los cambios de esta fase bajan el texto repetido del 58 % al
36 % y suben el texto propio a más del doble. El efecto en los buscadores solo se verá después.

Las maquetas se aprobaron el 2026-12-29. La guía de los textos está en
[contracts/catalogo.md](contracts/catalogo.md) y los datos nuevos en
[contracts/site-data.md](contracts/site-data.md).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Decidir si un paquete sirve (Priority: P1)

Alguien llega a la página de un paquete y entiende, en su idioma, qué hace, qué instala y qué puede
hacer con él, sin salir a otra página.

**Why this priority**: es la razón de la página y lo que más texto propio aporta.

**Independent Test**: abrir la página de un paquete en español y en inglés y encontrar la
descripción, las funciones, la orden que instala y el resumen del tutorial.

**Acceptance Scenarios**:

1. **Given** un paquete con textos propios, **When** se abre en español, **Then** el resumen, la
   descripción y las funciones están en español.
2. **Given** un paquete sin textos propios, **When** se abre, **Then** muestra la descripción del
   paquete, como hoy, y la página se genera.
3. **Given** un paquete cuya orden no se llama como él (fd-find, ripgrep), **When** se abre, **Then**
   la página dice qué orden instala.
4. **Given** un paquete con tutorial, **When** se abre, **Then** ve de qué trata y sus pasos.

---

### User Story 2 - Comparar con lo que trae la distribución (Priority: P1)

Quien usa Debian o Ubuntu ve qué versión incluye su sistema y cuál hay aquí.

**Why this priority**: es el motivo de existir del repositorio y hoy no aparece.

**Independent Test**: comparar la tabla de un paquete con lo que ofrece un sistema limpio.

**Acceptance Scenarios**:

1. **Given** un paquete que Debian 13 incluye con otra versión, **When** se abre su página, **Then**
   la fila de Debian 13 muestra las dos versiones.
2. **Given** una suite que no lo incluye, **Then** la tabla lo dice.
3. **Given** un nombre que en la distribución es otro programa (yq), **Then** MUST NOT mostrarse la
   versión de ese otro programa como si fuera el mismo.
4. **Given** que la consulta a una distribución falla, **When** se publica, **Then** la publicación
   sigue y la página conserva los últimos datos, con su fecha.

---

### User Story 3 - Leer y copiar órdenes como en una terminal (Priority: P2)

Las órdenes y su resultado se ven como en una terminal, y lo copiado se puede pegar tal cual.

**Why this priority**: mejora la lectura de 154 páginas; hoy ya se pueden copiar.

**Independent Test**: copiar un bloque con un documento incrustado, pegarlo en una terminal y
obtener el resultado que muestra la misma ventana.

**Acceptance Scenarios**:

1. **Given** un bloque con varias órdenes, **Then** cada una empieza con `$` y sus continuaciones
   con `>`.
2. **Given** ese bloque, **When** se copia con el botón o seleccionando, **Then** el texto no
   contiene esos símbolos.
3. **Given** una orden seguida de su resultado, **Then** los dos están en la misma ventana y se
   distinguen.
4. **Given** el tema claro, **Then** la ventana sigue siendo oscura y su contraste es suficiente.

---

### User Story 4 - Descubrir paquetes parecidos (Priority: P3)

Desde un paquete se llega a otros que se usan con él o en su lugar.

**Independent Test**: recorrer los enlaces y comprobar que todo paquete recibe alguno.

**Acceptance Scenarios**:

1. **Given** cualquier paquete con textos propios, **Then** muestra entre tres y cinco relacionados
   con su resumen.
2. **Given** un relacionado que se retiró, **Then** se omite con un aviso.

### Edge Cases

- **Datos anteriores a esta fase**: la página se genera sin las secciones nuevas.
- **Numeración propia de la distribución** (el `zig` de Ubuntu es un metapaquete `4ubuntu2`): dice
  que lo incluye, sin versión.
- **Versión nueva del programa**: la descripción sigue publicada; el mantenedor puede listar las
  revisadas con una versión anterior.
- **Bloque que no se puede analizar como shell**: la comprobación del repositorio del sitio falla.

## Requirements *(mandatory)*

### Functional Requirements

**Textos**

- **FR-001**: Cada paquete MAY tener textos propios del sitio, en inglés y español: descripción,
  de cuatro a seis funciones y, en español, el resumen. Sin ellos se usa la descripción del paquete.
- **FR-002**: Los textos MUST NOT cambiar el `.deb` ni exigir una revisión del paquete.
- **FR-003**: Cada función MUST haberse comprobado en el programa publicado o en su documentación
  oficial, por un agente distinto del que la escribió. El texto MUST registrar la versión comprobada.
- **FR-004**: Los textos MUST NOT nombrar otros repositorios de la comunidad.
- **FR-005**: La página MUST mostrar el resumen de cada tutorial y sus pasos.

**Datos**

- **FR-006**: La página MUST mostrar las órdenes que instala, el autocompletado, la página de
  manual, el tamaño y las dependencias, tomados de los índices publicados.
- **FR-007**: La página MUST mostrar por suite la versión de la distribución junto a la propia, y la
  fecha de la consulta.
- **FR-008**: La consulta MUST ir separada de la publicación: su fallo MUST NOT detenerla ni borrar
  los datos anteriores.
- **FR-009**: Los campos nuevos MUST ser opcionales; `schema` sigue en 1.

**Páginas**

- **FR-010**: La página MUST enlazar de tres a cinco relacionados, elegidos a mano. Todo paquete con
  textos MUST recibir al menos un enlace de otro.
- **FR-011**: La página MUST decir dónde informar un fallo del paquete y uno del programa, y enlazar
  las novedades de la versión cuando upstream está en GitHub.
- **FR-012**: Las órdenes por versión de la distribución MUST seguir siendo una por suite.

**Terminal**

- **FR-013**: Los bloques de órdenes MUST verse como una terminal oscura en los dos temas, en todo
  el sitio, con la orden y su resultado en la misma ventana.
- **FR-014**: Los símbolos `$` y `>` MUST NOT formar parte del texto copiado ni seleccionable.
- **FR-015**: El aspecto MUST funcionar sin JavaScript.
- **FR-016**: Los archivos (YAML, TOML…) MUST distinguirse de las órdenes.

### Key Entities

- **Texto de catálogo**: textos y relacionados de un paquete, con la versión comprobada.
- **Contenido del paquete**: lo que instala, por la versión publicada.
- **Versión de la distribución**: nombre y versión del paquete equivalente en cada suite.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Los 77 paquetes tienen resumen, descripción y funciones en los dos idiomas.
- **SC-002**: La mediana de texto repetido de las páginas de paquete en español baja del 54 % a
  menos del 42 %.
- **SC-003**: Todo paquete recibe al menos un enlace desde otra página de paquete.
- **SC-004**: El texto de cada bloque de órdenes es idéntico al de antes del cambio.
- **SC-005**: Ninguna página supera el límite de tamaño del sitio (100 KB).
- **SC-006**: Con la consulta a las distribuciones caída, el sitio se publica igual.

## Assumptions

- La versión de la distribución es informativa: APT decide lo que instala.
- Se consulta la rama principal de cada suite y las actualizaciones de Ubuntu; no backports.
- Los datos cambian poco: basta una consulta por semana.

## Fuera de alcance

- Unir las siete órdenes por versión en una sola.
- Páginas que comparen OpenTepache con otros repositorios.
- Capturas de pantalla, valoraciones y comentarios.
