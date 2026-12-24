# Feature Specification: Versiones de seguridad con espera corta

**Feature Branch**: `016-security-cooldown`

**Created**: 2026-12-16

**Status**: Draft

**Input**: User description: "Versiones de seguridad con espera corta en el detector de versiones
upstream (specs/005, FR-004a). Hoy toda versión nueva espera watch.cooldown (48 h) desde su
publicación. hugo saca versiones muy seguido y casi todas corrigen avisos de seguridad (p. ej.
v0.172.3 corrige GHSA-cr4m-55q6-j7x8 y espera 48 h). Una versión que corrige vulnerabilidades no
debe esperar los 2 días. Señal: avisos GHSA publicados del repositorio upstream y de la GitHub
Advisory Database; espera de seguridad de 6 h, global; solo se consultan los avisos cuando una
versión todavía espera; un error nunca acorta la espera; el PR lo marca como de seguridad; el
auto-merge no cambia; el resumen del ciclo lo distingue."

## Contexto

El detector de versiones (specs/005-upstream-release-watch) propone cada versión estable nueva
como PR, pero solo cuando lleva publicada upstream al menos `watch.cooldown` (48 h, FR-004a). La
espera cubre los assets que upstream sube con retraso y da margen a que un release roto o
malicioso se retire antes de llegar a los usuarios.

Esa espera es igual para todas las versiones. Cuando una versión corrige una vulnerabilidad, los
usuarios de OpenTepache se quedan dos días con la versión vulnerable aunque la corrección ya esté
publicada. Es el caso habitual de hugo: entre el 5 y el 14 de diciembre de 2026 publicó cinco
versiones, y cuatro corregían avisos de seguridad publicados en su propio repositorio.

Esta fase acorta la espera, y solo ella, para las versiones que corrigen un aviso de seguridad
publicado. Todo lo demás del detector y del PR sigue igual.

## Clarifications

### Session 2026-12-16

- Q: ¿Deben acortar la espera los avisos de cualquier severidad, o solo de cierta severidad en adelante? → A: Cualquier severidad (baja, media, alta, crítica o sin severidad declarada).
- Q: ¿Cómo se identifica a un paquete en la base global de avisos de GitHub? → A: Solo con un campo opcional del manifiesto (ecosistema y nombre); sin él no se consulta la base global y nada se deduce.
- Q: ¿Deben contar los avisos de la base global que GitHub todavía no ha revisado? → A: No; de la base global solo cuentan los avisos revisados (los del repositorio upstream cuentan todos los publicados).
- Q: ¿Qué pasa cuando una versión cumple su espera justo después de un ciclo completo (hoy uno cada 24 h)? → A: El estado del detector guarda cuándo cumple su espera cada versión pendiente; en las horas sin ciclo completo se revisan solo los paquetes con una versión que ya la cumplió.
- Q: Si v1 corrige un aviso y después salen v2, v3… antes de integrar v1, ¿qué versiones van por la espera de seguridad? → A: La versión que el aviso declara corregida y las posteriores de su misma serie (0.172.3 → también 0.172.4, 0.172.5); una serie nueva (0.173.0) espera la espera normal.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Una versión que corrige un aviso llega el mismo día (Priority: P1)

El mantenedor quiere que, cuando upstream publica una versión que corrige una vulnerabilidad
declarada en un aviso de seguridad, el detector la proponga tras la espera de seguridad (6 h) en
lugar de las 48 h, con las mismas comprobaciones de siempre.

**Why this priority**: es el objetivo de la fase: reducir el tiempo que los usuarios pasan con una
versión vulnerable cuando la corrección ya existe.

**Independent Test**: con releases y avisos simulados, una versión publicada hace 7 h cuyo aviso la
declara corregida se propone; la misma versión sin aviso sigue esperando hasta las 48 h.

**Acceptance Scenarios**:

1. **Given** el manifiesto en `main` en 0.172.2 y upstream con 0.172.3 publicada hace 7 h y un
   aviso publicado cuya versión corregida es 0.172.3, **When** corre un ciclo, **Then** propone
   0.172.3.
2. **Given** lo mismo pero la versión publicada hace 3 h, **When** corre un ciclo, **Then** no la
   propone todavía y el resumen dice cuándo será elegible (a las 6 h).
3. **Given** 0.172.3 publicada hace 7 h sin ningún aviso que la declare corregida, **When** corre
   un ciclo, **Then** no la propone y sigue esperando las 48 h, como hoy.
4. **Given** un aviso cuya versión corregida es igual o menor que la del manifiesto en `main`,
   **When** corre un ciclo, **Then** ese aviso no acorta la espera (la versión actual ya no está
   afectada).
5. **Given** un aviso retirado (withdrawn), **When** corre un ciclo, **Then** no cuenta.
6. **Given** un aviso que declara corregida la 0.172.3, el manifiesto en 0.172.2 y upstream con
   0.172.4 y 0.173.0 publicadas hace 7 h, **When** corre un ciclo, **Then** propone la 0.172.4
   (misma serie) y no la 0.173.0, que espera las 48 h.
7. **Given** un ciclo completo que acaba de correr con 0.172.3 de seguridad publicada hace 1 h,
   **When** el detector se lanza 6 h después sin que venza el ciclo completo, **Then** revisa solo
   ese paquete y propone la 0.172.3.

---

### User Story 2 - El PR dice que es de seguridad (Priority: P2)

El mantenedor quiere distinguir de un vistazo un PR de seguridad de uno normal, para revisarlo e
integrarlo primero, y saber qué corrige.

**Why this priority**: sin esta marca, el PR llega antes pero se revisa como uno más; la decisión
del mantenedor fue no añadir auto-merge especial, así que la prioridad la da la revisión manual.

**Independent Test**: el PR generado para una versión de seguridad lleva la etiqueta `security`,
la marca en el título y una tabla con cada aviso; el de una versión normal no lleva nada de eso.

**Acceptance Scenarios**:

1. **Given** una candidata de seguridad, **When** el detector abre o actualiza su PR, **Then** el
   PR lleva la etiqueta `security`, el título lleva una marca de seguridad y el cuerpo una tabla
   con cada aviso que corrige: identificador GHSA, severidad, resumen y enlace.
2. **Given** un PR de seguridad abierto para 0.172.3, **When** el detector lo actualiza a 0.172.4
   (misma serie), **Then** conserva la marca y la tabla con los mismos avisos; **When** lo actualiza
   a 0.173.0 tras cumplir las 48 h (otra serie, sin avisos propios), **Then** se quitan la etiqueta,
   la marca y la tabla (FR-010).
3. **Given** una candidata de seguridad en un paquete con `auto_merge`, **When** se abre el PR,
   **Then** el auto-merge se decide igual que hoy (FR-013 a FR-015a de specs/005): ni se activa ni
   se desactiva por ser de seguridad.

---

### User Story 3 - El resumen del ciclo distingue las propuestas de seguridad (Priority: P3)

El mantenedor quiere ver en el resumen de cada ciclo qué versiones se propusieron por la espera
de seguridad, cuáles esperan todavía y si alguna consulta de avisos falló.

**Why this priority**: es información de operación; el valor principal ya lo dan P1 y P2.

**Independent Test**: un ciclo con una propuesta de seguridad, una en espera y una consulta fallida
produce un resumen que muestra las tres situaciones por separado.

**Acceptance Scenarios**:

1. **Given** un ciclo que propone una versión por la espera de seguridad, **When** termina, **Then**
   el resumen la marca como de seguridad con los avisos que corrige.
2. **Given** una consulta de avisos que falla para un paquete, **When** termina el ciclo, **Then**
   el resumen lo informa para ese paquete y su versión siguió con la espera normal.

### Edge Cases

- **Varias versiones esperando**: se propone la versión estable más alta que ya sea elegible, sea
  por la espera normal o por la de seguridad (FR-004 de specs/005 no cambia).
- **Versiones posteriores a la corrección**: si el aviso declara corregida la 0.172.3 y upstream
  ya publicó la 0.172.4 (quizá para arreglar una regresión de la 0.172.3), la 0.172.4 es de la
  misma serie y también tiene la espera de seguridad. La 0.173.0 es de otra serie: espera la normal
  aunque incluya la corrección.
- **Releases muy seguidos** (p. ej. v1 a las 0 h, v2 a las 2 h, v3 a las 6 h, v4 a las 18 h y luego
  uno diario): cada versión cuenta su espera desde su propia publicación; en cada revisión se
  propone la más alta que ya la cumplió y el PR único del paquete se actualiza en su lugar, saltando
  las intermedias. Si no se integra, el PR avanza a la versión más alta elegible en cada revisión.
- **Versión corregida con formato distinto**: los avisos escriben la versión corregida con o sin
  `v` inicial, a veces con operador (`>= 1.2.3`) o varias separadas por comas; se comparan como
  versiones después de quitar esos adornos. Una versión corregida que no se puede interpretar no
  cuenta.
- **Aviso sin versión corregida**: no cuenta (no dice que la candidata corrija nada).
- **Error de la consulta**: si la consulta de avisos falla, se agota el presupuesto de peticiones
  (`watch.rate_reserve`) o la respuesta no se entiende, la versión espera las 48 h normales. Un
  error nunca acorta la espera.
- **Espera de seguridad mayor que la normal o negativa**: la configuración se rechaza.
- **Espera de seguridad de 0 h**: válida; una versión de seguridad se propone en el primer ciclo
  que la ve.
- **Ciclo lanzado a mano**: aplica la misma regla (como FR-004a).
- **Paquete sin repositorio upstream en GitHub o sin identificador en la base global**: solo se
  consulta lo que exista; sin fuentes, espera las 48 h.
- **Aviso publicado tarde**: si el aviso aparece después de que la versión cumplió la espera de
  seguridad, la versión se propone cuando el siguiente ciclo completo lo vea (24 h como mucho), o
  antes si cumple la espera normal.
- **Aviso publicado después de que la versión ya se propuso por la espera normal**: no cambia
  nada; la versión ya está propuesta.

## Requirements *(mandatory)*

### Functional Requirements

**Señal**

- **FR-001**: Una candidata MUST considerarse de seguridad solo si al menos un aviso de seguridad
  publicado y no retirado declara una versión corregida P mayor que la versión del manifiesto en
  `main`, y la candidata es P o una versión posterior de la misma serie que P (comparando como
  versiones, algoritmo de specs/005). La serie de P son las versiones que empiezan con P sin su
  último componente (la serie de 0.172.3 es 0.172.x; la de 26.1, 26.x). Una versión de otra serie
  MUST NOT ser de seguridad por ese aviso aunque lo incluya.
  La severidad del aviso no importa: cuenta cualquiera (baja, media, alta, crítica o sin
  severidad declarada).
- **FR-002**: Las fuentes de avisos MUST ser: los avisos publicados del repositorio upstream del
  paquete y, si el manifiesto identifica el paquete en la base global de avisos de GitHub
  (ecosistema y nombre), los avisos revisados de esa base que lo afecten; los avisos sin revisar
  de la base global MUST NOT contar. Ninguna otra fuente cuenta; en
  particular, el texto de las notas del release MUST NOT acortar la espera.
- **FR-003**: El identificador del paquete en la base global (ecosistema y nombre) MUST ser un campo
  opcional del manifiesto y MUST NOT deducirse de otros datos (ni del repositorio upstream ni del
  lenguaje); sin él, solo se consultan los avisos del repositorio upstream.

**Espera**

- **FR-004**: La espera de seguridad MUST ser de 6 horas por defecto y configurable solo de forma
  global en el repositorio de paquetes, junto a la espera normal. MUST NOT ser negativa ni mayor
  que la espera normal; una configuración así MUST rechazarse al cargarla. Si no se
  configura y la espera normal es menor que 6 h, la espera de seguridad es igual a la normal.
- **FR-005**: Una candidata de seguridad MUST ser elegible cuando lleva publicada upstream al menos
  la espera de seguridad; las demás siguen necesitando la espera normal (FR-004a de specs/005).
  Ambas se cuentan desde la publicación del release upstream y aplican también a los ciclos
  lanzados a mano.

**Consultas**

- **FR-006**: Los avisos de un paquete MUST consultarse solo cuando el ciclo tiene para él una
  versión estable más nueva que todavía no cumple la espera normal. Un paquete sin versiones en
  espera MUST NOT gastar peticiones en avisos.
- **FR-007**: Las consultas de avisos MUST respetar el presupuesto de peticiones del ciclo
  (`watch.rate_reserve`): si no queda presupuesto, no se consulta.
- **FR-008**: Si una consulta falla o devuelve algo que no se entiende, la versión MUST seguir con
  la espera normal, el resumen del ciclo MUST informarlo para ese paquete y el fallo MUST
  notificarse al mantenedor como los demás errores del ciclo (issue `watch`, con el paquete, la
  fuente y el motivo). Quedarse sin presupuesto no es un fallo: solo se informa en el resumen.
  Un error MUST NOT acortar la espera.

**PR y resumen**

- **FR-009**: El PR de una candidata de seguridad MUST llevar la etiqueta de seguridad
  (configurable, por defecto `security`), una marca de
  seguridad en el título y una tabla con cada aviso que la candidata corrige (identificador GHSA,
  severidad, resumen y enlace). El PR de una candidata normal MUST NOT llevar ninguna de las tres.
- **FR-010**: Al actualizar un PR existente, la etiqueta, la marca y la tabla MUST reflejar la
  candidata nueva: se quitan si deja de ser de seguridad y se ponen si pasa a serlo.
- **FR-011**: El auto-merge MUST decidirse con las reglas de FR-013 a FR-015a de specs/005, sin
  depender de que la candidata sea de seguridad.
- **FR-012**: Las comprobaciones del PR (verify, licencia, salto de versión mayor y las demás de
  specs/005) MUST aplicarse igual a una candidata de seguridad.
- **FR-013**: El resumen del ciclo MUST distinguir las versiones propuestas por la espera de
  seguridad (con sus avisos), las versiones de seguridad que aún esperan (con la hora en que serán
  elegibles) y los paquetes cuya consulta de avisos falló.

**Revisión al cumplir la espera**

- **FR-014**: El detector MUST guardar entre ciclos, para cada paquete con versiones estables más
  nuevas que todavía esperan, el momento de su siguiente revisión: el más temprano entre cuando
  alguna cumplirá su espera y, para las que esperan la normal, cuando cumplirían la de seguridad
  (para notar un aviso publicado en sus primeras horas).
- **FR-015**: Cuando el detector se lanza y el ciclo completo no ha vencido (`watch.interval`), MUST
  revisar solo los paquetes cuyo momento guardado ya pasó, con las mismas reglas que un ciclo
  completo. Si no hay ninguno, MUST terminar sin consultar a GitHub. Una revisión parcial MUST NOT
  contar como ciclo completo.
- **FR-016**: Si el estado guardado se pierde, el detector MUST seguir funcionando con los ciclos
  completos (como hoy); solo se pierde la revisión anticipada hasta el siguiente ciclo completo.

### Key Entities

- **Aviso de seguridad**: identificador GHSA, severidad, resumen, enlace, fecha de publicación, si
  está retirado y las versiones corregidas. Viene del repositorio upstream o de la base global.
- **Candidata**: la versión que el detector propone (data-model de specs/005), ahora con la lista
  de avisos que corrige; es de seguridad si la lista no está vacía.
- **Espera de seguridad**: duración global, junto a la espera normal; 6 h por defecto.
- **Identificador en la base global**: ecosistema y nombre del paquete upstream en la base global
  de avisos (p. ej. `go` y `github.com/gohugoio/hugo`); opcional por manifiesto.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Una versión upstream cuyo aviso ya está publicado cuando cumple la espera de
  seguridad se propone como PR a más tardar una hora después (unas 7 h tras su publicación, frente
  a 48–72 h hoy); si el aviso se publica más tarde, a más tardar en el siguiente ciclo completo
  (24 h). Una versión normal se propone a más tardar una hora después de las 48 h.
- **SC-002**: Ninguna versión sin aviso que la declare corregida se propone antes de la espera
  normal (0 casos en las pruebas, incluidos los de error de consulta).
- **SC-003**: Un ciclo sin versiones en espera hace las mismas peticiones que antes de esta fase, y
  un lanzamiento horario sin versiones que hayan cumplido su espera no hace ninguna.
- **SC-004**: El mantenedor identifica un PR de seguridad sin abrirlo (etiqueta y título) y sabe qué
  avisos corrige sin salir del PR.
- **SC-005**: Con los releases y avisos reales de hugo de diciembre de 2026 como datos de prueba,
  la 0.172.3 se habría propuesto unas 42 h antes que con la regla actual.

## Assumptions

- Los avisos los publica quien administra el repositorio upstream o GitHub tras revisarlos; se
  confía en ellos como en el propio release, que ya pasa por las comprobaciones de specs/005 y del
  pipeline (firma, procedencia, licencia, pruebas).
- 6 h bastan para cubrir los assets subidos con retraso en los paquetes actuales; si un asset falta,
  el PR falla su comprobación como hoy y el siguiente ciclo lo reintenta.
- La espera normal (48 h) y el intervalo del ciclo completo (24 h) no cambian; el disparador ya
  lanza el detector cada hora (specs/005), y esta fase usa esos lanzamientos para las revisiones
  parciales.
- El auto-merge sigue desactivado en todos los paquetes; esta fase no lo cambia (decisión del
  mantenedor).
- Cambia debfactory (detector, configuración, cliente de GitHub, manifiesto) y en packages solo la
  configuración del detector y `debfactory.version`. Llenar el identificador en la base global de
  algún manifiesto queda para cuando haga falta; no es parte de esta fase.
- Las pruebas no llaman a GitHub: usan servidores falsos con avisos y releases simulados.
