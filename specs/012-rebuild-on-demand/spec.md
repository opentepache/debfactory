# Feature Specification: Reconstrucción solo bajo demanda

**Feature Branch**: `012-rebuild-on-demand`

**Created**: 2026-12-09

**Status**: Draft

**Input**: User description: "Reconstrucción solo bajo demanda: que el pipeline reconstruya y
pruebe únicamente los paquetes que cambian, y que la reconstrucción completa de lo publicado sea
opcional. Un cambio de debfactory.version o de la configuración compartida no reconstruye nada por
sí mismo; la reconstrucción y comparación completa solo ocurre si el PR lleva la etiqueta
rebuild-all; el resumen del PR avisa cuando el cambio toca rutas de construcción o la
configuración; se mantienen las garantías de la constitución."

## Contexto

La fase 010 (specs/010-incremental-fast-pipeline, FR-007–FR-012) hizo que un cambio de la
herramienta solo reconstruya lo publicado si toca su **conjunto de construcción**. En la práctica
eso ocurre en casi todos los cambios: el conjunto incluye la configuración, los manifiestos, la
descarga, la verificación de upstream y las dependencias del módulo. Además, cualquier cambio en la
configuración compartida de `packages` también reconstruye y compara todo lo publicado.

Resultado: un PR que solo sube la versión de la herramienta o cambia una línea de configuración
reconstruye, pasa lintian y compara todos los paquetes publicados (más de 20 minutos en
packages#93, #94 y #97), aunque ningún paquete haya cambiado. La PC repite la comparación al
publicar en `main`.

El mantenedor decide que el costo de esa comprobación preventiva no compensa: cada paquete se
reconstruye y prueba cuando cambia, y la comprobación completa queda disponible a petición.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Un PR solo construye los paquetes que cambia (Priority: P1)

El mantenedor (o el detector de versiones) abre un PR que actualiza uno o varios paquetes y,
quizá, también la configuración compartida o la versión de la herramienta. El pipeline construye,
prueba y verifica solo los paquetes cuyo manifiesto, lockfile o carpeta cambió. No toca los demás
paquetes publicados.

**Why this priority**: es el caso más frecuente (cada versión nueva de un paquete) y el que hoy se
alarga cuando coincide con un cambio de configuración o de herramienta.

**Independent Test**: un PR que cambia el manifiesto de un paquete y una línea de la configuración
compartida construye y prueba solo ese paquete; ningún otro paquete publicado se reconstruye ni se
compara.

**Acceptance Scenarios**:

1. **Given** un PR que cambia el manifiesto o el lockfile de un paquete, **When** corre el
   pipeline, **Then** se construye y prueba solo ese paquete.
2. **Given** un PR que cambia un paquete y además la configuración compartida, **When** corre el
   pipeline, **Then** se construye y prueba solo ese paquete y el resumen avisa del cambio de
   configuración.
3. **Given** la publicación en `main` tras integrar ese PR, **When** corre, **Then** la PC verifica,
   reconstruye en local y publica solo ese paquete, como hoy, sin comparar los demás.

---

### User Story 2 - Un cambio de herramienta o de configuración no reconstruye nada (Priority: P1)

El mantenedor sube la versión de la herramienta o cambia la configuración compartida, sin tocar
ningún paquete. El PR valida los manifiestos, el plan y la auditoría, y termina en minutos. Ningún
paquete publicado se reconstruye ni se compara. El resumen dice qué cambió (rutas de construcción de
la herramienta, archivos de configuración) para que el mantenedor decida si pide la comprobación
completa.

**Why this priority**: es el costo recurrente que motiva la fase (tres PR de este tipo en dos días,
cada uno de más de 20 minutos).

**Independent Test**: un PR que solo sube la versión de la herramienta a una versión que cambia
rutas de construcción termina sin construir ningún paquete y el resumen lista esas rutas y cómo
pedir la comprobación completa; lo mismo para un PR que solo cambia la configuración compartida.

**Acceptance Scenarios**:

1. **Given** un PR que solo cambia la versión de la herramienta, aunque el cambio toque rutas de
   construcción, **When** corre el pipeline, **Then** no se reconstruye ni se compara ningún paquete
   publicado, y el resumen lista las rutas de construcción cambiadas con el aviso de que no se
   comprobaron.
2. **Given** un PR que solo cambia la configuración compartida, **When** corre el pipeline,
   **Then** no se reconstruye ni se compara ningún paquete publicado, todos los manifiestos se
   validan contra la configuración nueva, y el resumen lista los archivos de configuración
   cambiados.
3. **Given** la publicación en `main` tras integrar cualquiera de esos PR, **When** corre, **Then**
   la PC tampoco reconstruye ni compara lo publicado, y el log dice por qué.
4. **Given** que la diferencia entre las dos versiones de la herramienta no se puede calcular,
   **When** corre el pipeline, **Then** no se reconstruye nada por ese motivo, y el resumen avisa
   que no se pudo determinar qué cambió y recomienda la comprobación completa.

---

### User Story 3 - La comprobación completa a petición (Priority: P2)

Cuando el mantenedor quiere comprobar que lo publicado sigue siendo reproducible con la herramienta
o la configuración nuevas, pone la etiqueta `rebuild-all` en el PR. El pipeline reconstruye y
compara todo lo publicado, en el PR y en la publicación en `main`, como hoy.

**Why this priority**: conserva la comprobación de reproducibilidad para cuando el mantenedor la
juzga necesaria (por ejemplo, un cambio grande en el armado de los `.deb`).

**Independent Test**: el mismo PR de herramienta de la historia 2, con la etiqueta `rebuild-all`,
reconstruye y compara todos los paquetes publicados; poner la etiqueta después vuelve a ejecutar el
PR.

**Acceptance Scenarios**:

1. **Given** un PR con la etiqueta `rebuild-all`, **When** corre el pipeline, **Then** se
   reconstruyen y comparan todos los paquetes publicados.
2. **Given** un PR que ya corrió sin la etiqueta, **When** el mantenedor la pone, **Then** el PR se
   vuelve a ejecutar con la comprobación completa.
3. **Given** la publicación en `main` de un PR integrado con la etiqueta, **When** corre, **Then**
   aplica la misma comprobación completa que el PR (nivel 1 en la PC; el nivel 2 ya comparado en el
   PR no se recompila, como hoy).

---

### Edge Cases

- Un cambio de herramienta altera sin querer cómo se arma un `.deb` y nadie pone la etiqueta: lo
  publicado no se toca (sigue siendo el `.deb` firmado de antes). La diferencia aparece cuando ese
  paquete publique una versión o revisión nueva, en su propia reconstrucción local en la PC, o en
  la siguiente comprobación completa.
- Un cambio de configuración deja un manifiesto sin encajar (por ejemplo, quita una arquitectura o
  una suite que el manifiesto excluye, o una etiqueta de lintian que el manifiesto silencia): la
  validación de todos los manifiestos falla en el PR, como hoy, aunque no se reconstruya nada.
- Un cambio de política que afecta el contenido ya publicado (quitar una licencia de la lista
  permitida, cambiar las reglas de lintian, cambiar cómo se deducen las dependencias de los
  binarios): la validación no lo detecta, porque solo una construcción lo revela. Sin la etiqueta,
  se descubre cuando el paquete afectado se construya de nuevo; por eso el resumen recomienda la
  comprobación completa para estos cambios (FR-010a).
- Un cambio de configuración que agrega una suite o arquitectura: la ampliación de las versiones
  publicadas a la suite nueva sigue su propio flujo (fase 007), que construye y prueba lo que
  amplía; esta fase no la cambia.
- No se pueden leer las etiquetas del PR (fallo de la API): se mantiene la falla segura actual y se
  hace la comprobación completa, para no saltarla si el mantenedor la pidió.
- Varios PR integrados entre dos publicaciones en `main`: basta que uno lleve la etiqueta para que
  la publicación haga la comprobación completa, como hoy.
- Un PR que cambia un paquete de nivel 2: se compila dos veces y se compara solo ese paquete, como
  hoy.

## Requirements *(mandatory)*

### Functional Requirements

**Qué se construye**

- **FR-001**: Un PR MUST construir, probar y verificar solo los paquetes cuyo manifiesto, lockfile
  o carpeta del paquete cambió respecto de la base.
- **FR-002**: Un cambio de la versión fijada de la herramienta MUST NOT, por sí mismo, reconstruir
  ni comparar ningún paquete publicado, toque o no rutas del conjunto de construcción.
- **FR-003**: Un cambio de la configuración compartida MUST NOT, por sí mismo, reconstruir ni
  comparar ningún paquete publicado. Sí MUST validar todos los manifiestos contra la configuración
  nueva, como hoy.
- **FR-004**: Que no se pueda calcular la diferencia entre las dos versiones de la herramienta MUST
  NOT forzar la reconstrucción; MUST quedar en el resumen como aviso.

**Comprobación completa a petición**

- **FR-005**: La etiqueta `rebuild-all` en un PR MUST reconstruir y comparar todo lo publicado;
  ponerla MUST volver a ejecutar el PR (como en la fase 010).
- **FR-006**: Si no se pueden leer las etiquetas del PR o de los PR integrados, el pipeline MUST
  hacer la comprobación completa (falla segura) e informarlo.
- **FR-007**: La publicación en `main` MUST aplicar la misma decisión que el PR: comprobación
  completa solo si alguno de los PR integrados lleva la etiqueta. El nivel 2 ya comparado en el PR
  MUST NOT recompilarse en la PC, como hoy.

**Información para decidir**

- **FR-008**: El resumen del PR MUST decir qué se decidió y por qué: los paquetes que se construyen,
  si hubo comprobación completa y por qué (etiqueta o falla segura).
- **FR-009**: Si el PR cambia la versión de la herramienta, el resumen MUST mostrar las dos
  versiones y las rutas del conjunto de construcción que cambiaron entre ellas (la primera y
  cuántas más; la lista completa queda en el plan), o "sin cambios de construcción", o que no se
  pudo determinar. Si alguna cambió y el PR no lleva la etiqueta, MUST
  avisar que lo publicado no se comprobó con la versión nueva y cómo pedirlo.
- **FR-010**: Si el PR cambia la configuración compartida, el resumen MUST listar los archivos
  cambiados con el mismo aviso.
- **FR-010a**: Si el cambio de configuración toca la política que decide el contenido de un paquete
  (las licencias permitidas o de excepción, las reglas de lintian, cómo se deducen las
  dependencias de los binarios, y los demás valores compartidos que entran en un `.deb`, como el
  mantenedor, la imagen de los autocompletados o las opciones del nivel 2), el resumen MUST recomendar explícitamente la etiqueta
  `rebuild-all` y decir por qué. La recomendación MUST NOT reconstruir nada por sí misma.
- **FR-011**: La publicación en `main` MUST dejar en su log la misma decisión y los mismos avisos.

**Garantías que se conservan**

- **FR-012**: Todo paquete que se publica MUST seguir pasando, antes de firmar, la verificación de
  la PC que exige la constitución (atestaciones, reconstrucción local del nivel 1 con el mismo
  sha256, doble compilación idéntica del nivel 2, lintian e instalación de prueba).
- **FR-013**: Esta fase MUST NOT cambiar la ampliación a suites o arquitecturas nuevas (fase 007),
  ni las acciones manuales (`rebuild`, `refresh`, `retire`, `site`).
- **FR-014**: La documentación de operación MUST explicar cuándo conviene poner la etiqueta (p. ej.
  cambios en el armado de los `.deb`, en la verificación de upstream o en las imágenes de prueba) y
  qué se arriesga sin ella.

### Key Entities

- **Decisión de reconstrucción**: lo que el pipeline decide para un PR o una publicación: los
  paquetes cambiados que construye, si hace la comprobación completa y su motivo (etiqueta o falla
  segura), y los avisos (rutas de construcción cambiadas, configuración cambiada, política de
  contenido cambiada con la recomendación de la etiqueta, diferencia no calculable).
- **Validación de manifiestos**: la comprobación barata (sin descargar ni construir) de cada
  manifiesto contra la configuración: plantillas y URLs, arquitecturas y suites excluidas, etiquetas
  de lintian silenciadas, bibliotecas embebidas declaradas, excepciones de licencia, lockfile y
  revisión. No detecta cambios de política que solo una construcción revela.
- **Etiqueta `rebuild-all`**: la única forma de pedir la comprobación completa de lo publicado.
- **Conjunto de construcción**: la lista de rutas de la herramienta cuyo cambio puede alterar un
  paquete (fase 010). Deja de decidir la reconstrucción y solo alimenta el aviso.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Un PR que solo sube la versión de la herramienta o solo cambia la configuración
  compartida termina en menos de 5 minutos, sin construir ningún paquete (hoy: más de 20 minutos).
- **SC-002**: La publicación en `main` de esos PR termina en menos de 5 minutos cuando no hay nada
  que publicar.
- **SC-003**: En un PR que actualiza un paquete, el número de paquetes construidos es exactamente el
  de paquetes cambiados (0 paquetes adicionales por cambios de configuración o de herramienta).
- **SC-004**: El 100 % de los PR con la etiqueta `rebuild-all` reconstruyen y comparan todo lo
  publicado, en el PR y en la publicación.
- **SC-005**: El 100 % de los PR que cambian rutas de construcción o la configuración sin la
  etiqueta lo dicen en su resumen, con el aviso de que no se comprobó lo publicado; el 100 % de los
  que cambian la política de licencias, lintian o dependencias recomiendan la etiqueta.

## Assumptions

- La reconstrucción local del nivel 1 en la PC y la doble compilación del nivel 2 de cada paquete
  que se publica bastan para la garantía de reproducibilidad de la constitución (principio VII): el
  mismo manifiesto produce el mismo `.deb`. La comprobación completa tras un cambio de herramienta
  era una salvaguarda adicional de la fase 010, no un requisito de la constitución.
- El mantenedor revisa el resumen de cada PR de herramienta o de configuración y decide si pone la
  etiqueta; no hace falta automatizar esa decisión.
- `ci.code_paths` de la configuración de `packages` deja de decidir la reconstrucción; su papel en
  la validación de manifiestos y en los avisos se resuelve en el plan.
- Esta fase sustituye de la fase 010: FR-008, FR-009 (la parte que prohíbe omitir la
  reconstrucción), FR-010, SC-004, y de su historia 2 el párrafo inicial ("si lo toca, reconstruye
  y compara todo") y los escenarios 2 y 4; lo demás de esa fase sigue igual.
