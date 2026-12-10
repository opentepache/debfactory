# Feature Specification: Pipeline incremental y más rápido

**Feature Branch**: `010-incremental-fast-pipeline`

**Created**: 2026-11-29

**Status**: Implementada (2026-12-01; PR opentepache/debfactory#1 y opentepache/packages#26)

**Input**: User description: "Fase 010: pipeline incremental y más rápido. (1) Ampliación
incremental del nivel 2 … (2) Reconstrucción selectiva al cambiar debfactory.version … (3) Lintian
del nivel 2 … (4) Pruebas de tool-install más rápidas … (5) Notificaciones …" (texto completo en la
conversación del 2026-11-29).

## Contexto

La fase 009 dejó el modelo hospedado: GitHub compila el nivel 2 y ejecuta la matriz de pruebas, y la
PC (runner `pub`) verifica, firma y publica. Al operarlo con ghostty, lazygit y uv aparecieron cinco
costos que esta fase corrige:

1. **Ampliaciones de nivel 2.** Agregar una suite o una arquitectura a una versión ya publicada no
   pasa por la matriz hospedada: va por el flujo local de la PC, que recompila el paquete completo
   en todas sus suites y arquitecturas (arm64 emulado). Con ghostty eso supera el límite de 2 horas
   del job de publicación. El nivel 1 ya es incremental (solo prueba la suite nueva), pero también
   corre en la PC.
2. **Cambios de herramienta.** Cada cambio de `debfactory.version` en el repositorio de paquetes
   reconstruye y compara todo lo publicado (ghostty 16 veces en GitHub, ~30 min), aunque el cambio
   de la herramienta no toque nada de la construcción.
3. **Lintian del nivel 2.** Cada punto revisa solo una mitad: en GitHub, lintian corre sobre el
   `.dsc` (job de fuente) pero no sobre los `.deb` (jobs de compilación), así que un error del `.deb`
   solo aparece en la PC al aceptar; y la PC revisa los `.deb` pero no el `.dsc`.
4. **Pruebas de la herramienta.** `just tool-install` tarda ~38 min (~8 de `just check` y ~30 de
   E2E), sobre todo por la matriz suite × arquitectura con arm64 emulado y por compilar y probar los
   paquetes de `testdata` dos veces. Los paquetes reales ya se prueban en arm64 nativo en GitHub.
5. **Notificaciones.** El paso de respaldo del workflow abre un issue duplicado cuando `ci main` ya
   informó el fallo, y los issues de etapas globales como `generate` no se cierran solos (casos
   reales: issues #19 y #20 del repositorio de paquetes).

## Clarifications

### Session 2026-11-29

- Q: Al ampliar una versión a una suite o arquitectura nueva, ¿qué ampliaciones se mueven a GitHub?
  → A: las de nivel 1 y nivel 2; se retira el flujo local de ampliaciones de la PC (FR-001).
- Q: Si al activar lintian en el nivel 2 un paquete ya publicado tiene errores, ¿qué se hace? → A: se
  corrigen (revisión nueva u override justificado por PR) antes de activar el gate, que bloquea todo
  desde el primer día (FR-015a).
- Q: Sin cambios de construcción, ¿la PR compila algún canario con la herramienta nueva? → A: no;
  solo valida manifiestos, plan y auditoría (FR-008).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Ampliar una versión de nivel 2 a una suite o arquitectura nueva (Priority: P1)

El mantenedor agrega una suite a la configuración (o quita una exclusión de suite o de arquitectura
de un manifiesto). El pipeline compila y prueba en GitHub solo las combinaciones nuevas, la PC
verifica solo esos artefactos y da por buenas las suites ya publicadas a partir del estado firmado,
y la ampliación se publica dentro del límite de tiempo del job de publicación.

**Why this priority**: es urgente antes de la siguiente suite: hoy ampliar ghostty no cabe en el
job de publicación y bloquearía el pipeline.

**Independent Test**: con ghostty publicado en trixie, forky, resolute y stonking, agregar una
suite nueva a la configuración publica ghostty en esa suite (amd64 y arm64); la matriz de GitHub
solo tiene compilaciones y pruebas de la suite nueva, la PC no compila ghostty, y los archivos de
las suites ya publicadas no cambian.

**Acceptance Scenarios**:

1. **Given** una versión de nivel 2 publicada en N suites, **When** se agrega una suite nueva no
   excluida, **Then** GitHub compila dos veces y prueba esa versión solo en la suite nueva y en cada
   arquitectura del paquete, la PC verifica esos artefactos (atestación, doble compilación,
   lintian, paquete fuente idéntico al publicado) y se publica sin recompilar las N suites.
2. **Given** una versión de nivel 2 publicada solo en amd64, **When** se quita la exclusión de
   arm64, **Then** GitHub compila y prueba arm64 en cada suite publicada y no excluida, y ningún
   archivo de amd64 cambia.
3. **Given** una versión de nivel 1 publicada, **When** se agrega una suite, **Then** GitHub prueba
   el `.deb` publicado en la suite nueva (todas las arquitecturas del paquete) y la PC no lo
   recompila ni lo vuelve a probar en las suites existentes.
4. **Given** una ampliación cuyo paquete fuente regenerado difiere del publicado (otro `.orig` u
   otros componentes, o, en una ampliación por arquitectura, otro `.dsc` de una suite ya
   publicada), **When** la PC la verifica, **Then** la ampliación falla con el
   archivo que difiere y no se publica nada de esa versión.
5. **Given** una ampliación y una versión nueva del mismo paquete en la misma ejecución, **When**
   se planifica, **Then** solo se publica la versión nueva en todas las suites (la ampliación de la
   versión vieja deja de hacer falta), como hoy.

---

### User Story 2 - Un cambio de herramienta solo reconstruye si toca la construcción (Priority: P1)

> **Sustituido por [specs/012-rebuild-on-demand](../012-rebuild-on-demand/spec.md) (FR-002–FR-006)**: solo la etiqueta `rebuild-all` compara todo lo publicado; un cambio de construcción, de configuración o una diferencia no calculable solo avisan. Afecta al párrafo inicial de esta historia y a sus escenarios 2 y 4.

El mantenedor sube `debfactory.version` en el repositorio de paquetes. El pipeline compara las dos
versiones de la herramienta: si el cambio no toca el código de construcción, la PR solo valida
(manifiestos, plan, auditoría) y no reconstruye lo publicado; si lo toca, reconstruye y compara todo
como hoy. Una etiqueta `rebuild-all` en la PR fuerza la reconstrucción completa.

**Why this priority**: cada cambio de herramienta cuesta hoy ~30 min de GitHub y bloquea la
integración; con varios cambios por semana es el mayor costo recurrente.

**Independent Test**: una PR que sube `debfactory.version` a un commit que solo cambia
documentación o el sitio termina sin compilar ningún paquete y lo dice en el informe; otra que
cambia código de construcción reconstruye y compara todo; la primera con la etiqueta `rebuild-all`
reconstruye todo.

**Acceptance Scenarios**:

1. **Given** una PR que cambia `debfactory.version` y el cambio de la herramienta no toca ningún
   archivo del conjunto de construcción, **When** corre la PR, **Then** no se reconstruye ningún
   paquete publicado y el informe dice qué se comparó para decidirlo (versiones de la herramienta y
   "sin cambios de construcción").
2. **Given** el mismo cambio pero tocando algún archivo del conjunto de construcción, **When** corre
   la PR, **Then** se reconstruyen y comparan todos los paquetes publicados, y el informe lista los
   archivos de construcción que cambiaron.
3. **Given** cualquier PR con la etiqueta `rebuild-all`, **When** corre, **Then** se reconstruyen y
   comparan todos los paquetes publicados aunque no haya cambios de construcción.
4. **Given** que no se puede determinar la diferencia entre las dos versiones (commit inexistente,
   historia reescrita, error al obtenerla), **When** corre la PR, **Then** se reconstruye todo
   (falla segura) y el informe dice por qué.
5. **Given** la publicación en `main` tras integrar el cambio, **When** corre, **Then** aplica la
   misma decisión que la PR y no vuelve a reconstruir lo que la PR ya comparó en GitHub.

---

### User Story 3 - Lintian también en el nivel 2 (Priority: P2)

Los `.deb` de nivel 2 pasan lintian en el mismo job de GitHub que los compila, y el paquete fuente
pasa lintian en la verificación de la PC, con la misma política de etiquetas que el nivel 1.

**Why this priority**: cierra un hueco de calidad y de licencias, pero ningún paquete publicado
tiene hoy un problema conocido.

**Independent Test**: un paquete de nivel 2 de prueba con un error de lintian en el `.deb` falla en
el job de compilación de GitHub; uno con un error en el paquete fuente falla en la PC; ambos con el
nombre de la etiqueta.

**Acceptance Scenarios**:

1. **Given** un `.deb` de nivel 2 con una etiqueta de lintian de nivel error, **When** se compila en
   GitHub, **Then** el job falla con la etiqueta y no produce un artefacto aceptable.
2. **Given** un paquete fuente (`.dsc`) de nivel 2 con una etiqueta de nivel error, **When** la PC
   lo verifica, **Then** la versión falla con la etiqueta y no se publica.
3. **Given** una etiqueta de seguridad, licencia o copyright, **When** el paquete la declara en sus
   overrides, **Then** el override se ignora y la etiqueta sigue fallando.
4. **Given** ghostty 1.4.0 publicado, **When** se prepara la activación del gate, **Then** lintian se
   corre sobre él y sus errores se corrigen (revisión nueva) o se justifican con overrides por PR
   antes de activarlo; desde la activación el gate bloquea todo.

---

### User Story 4 - Pruebas de la herramienta en 15 minutos o menos (Priority: P2)

El mantenedor ejecuta `just tool-install` tras cada cambio de la herramienta. La suite prueba la
herramienta (escenarios de publicación, fallos, reconstrucción, verificación, nivel 2) y no la
matriz completa de suites × arquitecturas, que ya cubre GitHub con los paquetes reales.

**Why this priority**: acelera cada iteración de la herramienta, pero no bloquea publicar.

**Independent Test**: en la PC del mantenedor, `just tool-install` completo termina en 15 minutos
o menos y los escenarios E2E que existen hoy siguen ejecutándose.

**Acceptance Scenarios**:

1. **Given** la suite actual, **When** se ejecuta `just check`, **Then** ya no compila ni prueba
   los paquetes de `testdata` (eso lo hace el E2E) y termina en 4 minutos o menos.
2. **Given** el E2E del repositorio, **When** se ejecuta, **Then** prueba arm64 en una sola suite y
   amd64 en todas; el E2E del sitio prueba solo amd64.
3. **Given** el proyecto de `testdata`, **When** corre el E2E, **Then** usa un paquete de nivel 1
   sintético (binario estático mínimo publicado como `tar.gz` con `SHA256SUMS`, servido en local,
   sin red externa) y un solo paquete real de canario (bob) que sí baja de upstream.
4. **Given** cualquier escenario E2E de hoy (fallos, reconstrucción desde git, verificación,
   nivel 2, toolchain, sincronización, accesibilidad), **When** se ejecuta la suite reducida,
   **Then** sigue presente y pasa.

---

### User Story 5 - Notificaciones sin duplicados y que se cierran solas (Priority: P3)

Cuando una ejecución de `main` falla, el mantenedor recibe un solo issue por causa; cuando una etapa
global vuelve a pasar, su issue se cierra solo.

**Why this priority**: es ruido operativo; no afecta lo publicado.

**Independent Test**: una ejecución que falla en `generate` con informe abre un solo issue; la
siguiente ejecución que pasa `generate` lo cierra con un comentario.

**Acceptance Scenarios**:

1. **Given** una ejecución de `ci main` que falla y ya informó el fallo, **When** corre el paso de
   respaldo del workflow, **Then** no abre otro issue.
2. **Given** una ejecución que termina antes de informar (corte, timeout, error previo), **When**
   corre el paso de respaldo, **Then** abre (o actualiza) el issue de respaldo como hoy.
3. **Given** un issue abierto de una etapa global (`generate`, `sync`, `site` u otra), **When** una
   ejecución posterior pasa esa etapa, **Then** el issue se cierra con un comentario que enlaza la
   ejecución.

---

### Edge Cases

- Se agrega una suite y a la vez una arquitectura: solo entran las combinaciones que faltan (suite
  nueva × todas las arquitecturas, más arquitectura nueva × suites existentes), sin duplicados.
- Una combinación de la ampliación falla en GitHub o en la PC (memoria, compilación, prueba,
  verificación): no se publica ninguna combinación nueva de esa versión (constitución VII: si la
  prueba falla en cualquier suite, no se publica en ninguna), las ya publicadas no se tocan y la
  siguiente ejecución reintenta la ampliación completa (el plan se recalcula desde el estado).
- Una suite ya publicada desaparece de la configuración durante una ampliación: no se amplía ni se
  retira en esa ejecución; se rige por las reglas de retiro de la fase 007.
- La herramienta cambió entre la publicación original y la ampliación: la suite nueva se compila con
  la herramienta vigente, pero el paquete fuente MUST seguir siendo idéntico al publicado; si no lo
  es, la ampliación falla y el mantenedor publica una revisión nueva.
- La etiqueta `rebuild-all` se pone después de que la PR ya corrió: la PR se vuelve a ejecutar al
  etiquetarla.
- Una PR de un fork no puede ponerse etiquetas: solo el mantenedor la pone; la falta de etiqueta
  nunca reduce lo que se compara cuando hay cambios de construcción.
- Cambia `debfactory.version` y además un manifiesto en la misma PR: el paquete del manifiesto se
  compila y prueba siempre; la decisión selectiva aplica solo a lo publicado sin cambios.
- El conjunto de construcción mismo cambia (se agrega una ruta): ese cambio cuenta como cambio de
  construcción.
- El canario real (bob) no está disponible en upstream o cambió: el E2E lo informa como fallo del
  canario, distinto de un fallo de la herramienta.
- `ci main` falla después de informar y antes de terminar: si el fallo final es el mismo que se
  informó (misma etapa), el respaldo no duplica; si después falla otra etapa sin informe (corte,
  timeout, pánico), el respaldo sí abre o actualiza su issue con esa etapa (constitución VIII: todo
  fallo se notifica).

## Requirements *(mandatory)*

### Functional Requirements

**Ampliación incremental**

- **FR-001**: Las ampliaciones (suite o arquitectura nueva de una versión ya publicada) de nivel 1 y
  de nivel 2 MUST ejecutarse en la matriz hospedada de GitHub, igual que las versiones nuevas; el
  flujo local de la PC para ampliaciones MUST retirarse del modo hospedado.
- **FR-002**: En una ampliación de nivel 2, la matriz MUST incluir solo las combinaciones nuevas
  (suite × arquitectura) con sus dos compilaciones y sus pruebas; en una ampliación de nivel 1,
  solo las pruebas del `.deb` publicado en las combinaciones nuevas.
- **FR-003**: La PC MUST verificar en una ampliación solo las combinaciones nuevas (atestación del
  workflow y commit de la ejecución; en nivel 2, doble compilación idéntica y lintian de los `.deb`
  y `.dsc` nuevos; en nivel 1, reconstrucción local del `.deb` con el sha256 publicado, lintian
  incluido, como exige la constitución IX; prueba de humo amd64 en la PC siempre que el paquete tenga amd64 (si lo excluye, rige el
  comportamiento actual): con un `.deb`
  amd64 nuevo si lo hay y, si la ampliación no trae ninguna combinación amd64 nueva, con el `.deb`
  amd64 ya publicado de esa versión, tomado del almacén y verificado contra el sha256 del estado) y
  MUST dar por buenas las combinaciones ya publicadas a partir de los sha256 del estado firmado, sin
  recompilarlas ni volver a probarlas en la matriz.
- **FR-003a**: Si cualquier combinación nueva falla (en GitHub o en la verificación de la PC), MUST
  NOT publicarse ninguna combinación nueva de esa versión.
- **FR-004**: En una ampliación de nivel 2, el `.orig` y sus componentes regenerados MUST ser
  idénticos byte a byte a los publicados, y el `.dsc` de cada suite ya publicada que se use (ampliación
  por arquitectura) MUST ser el publicado; la suite nueva tiene su propio `.dsc` (sufijo de suite);
  si algo difiere, la ampliación MUST fallar con
  el archivo que difiere.
- **FR-005**: La entrada de auditoría de una ampliación MUST registrar solo las suites o
  arquitecturas agregadas y sus archivos nuevos, como hoy; la auditoría MUST seguir rechazando una
  ampliación que cambie un archivo publicado.
- **FR-005a**: La procedencia (`provenance.json`) de una versión ampliada MUST conservar sin cambios
  las atestaciones, pruebas, `.buildinfo` y run de las combinaciones ya publicadas (tomadas de la
  procedencia anterior, no regeneradas) y agregar las combinaciones nuevas con el run de la
  ampliación; cada atestación MUST indicar el run que la produjo, y `debfactory verify` MUST
  comprobar cada `.deb` contra su propio run. Los metadatos de las combinaciones ya publicadas que
  la PC repone en `dist/` MUST derivarse de la procedencia anterior y del estado, nunca inventarse.
- **FR-006**: Una ampliación de nivel 2 de ghostty a una suite MUST cumplir los tiempos de SC-001.

**Reconstrucción selectiva**

- **FR-007**: La herramienta MUST declarar en su propio repositorio un **conjunto de construcción**:
  la lista de rutas cuyo cambio puede alterar un paquete construido (construcción, paquete fuente,
  lockfile, imágenes de compilación y prueba, gates, y la propia lista).
- **Sustituido por [specs/012-rebuild-on-demand](../012-rebuild-on-demand/spec.md) (FR-002–FR-006)**: solo la etiqueta `rebuild-all` compara todo lo publicado; un cambio de construcción, de configuración o una diferencia no calculable solo avisan. Afecta a FR-008, a la última frase de FR-009 y a FR-010.
- **FR-008**: Cuando una PR cambia `debfactory.version`, el plan MUST comparar la versión anterior y
  la nueva de la herramienta contra el conjunto de construcción: si ninguna ruta cambió, MUST omitir
  la reconstrucción y comparación de lo publicado (sin canario: la PR solo valida manifiestos, plan
  y auditoría, y la herramienta nueva queda cubierta por sus propias pruebas); si alguna cambió,
  MUST reconstruir y comparar todo lo publicado, como hoy.
- **FR-009**: Una etiqueta `rebuild-all` en la PR MUST forzar la reconstrucción y comparación de todo
  lo publicado; agregar la etiqueta MUST volver a ejecutar la PR. MUST NOT existir ninguna forma
  manual de omitir la reconstrucción cuando el conjunto de construcción cambió.
- **FR-010**: Si la diferencia entre las dos versiones no se puede determinar, el plan MUST
  reconstruir todo (falla segura) e informarlo.
- **FR-011**: El informe de la PR MUST decir qué decidió y por qué: versiones de la herramienta, rutas
  de construcción cambiadas (o "sin cambios de construcción") y si hubo `rebuild-all`.
- **FR-012**: La comprobación de código de la publicación en `main` MUST aplicar la misma decisión
  que la PR para el nivel 1 y MUST conservar el comportamiento actual de no recompilar el nivel 2 ya
  comparado en la PR.

**Lintian del nivel 2**

- **FR-013**: Cada job de compilación de nivel 2 en GitHub MUST pasar lintian sobre sus `.deb` con la
  política de etiquetas vigente; un fallo MUST hacer fallar el job. El lintian del `.dsc` en el job
  de fuente se mantiene.
- **FR-014**: La verificación de la PC MUST pasar lintian sobre el paquete fuente (`.dsc`) de nivel 2
  antes de firmar, además del lintian de los `.deb` que ya hace (constitución IX).
- **FR-015**: Las etiquetas de seguridad, licencia y copyright MUST seguir sin poder silenciarse con
  overrides en ambos puntos.
- **FR-015a**: Antes de activar el gate, lintian MUST correrse sobre todos los paquetes de nivel 2 ya
  publicados; cada error MUST corregirse en `debian/` (revisión nueva) u ocultarse con un override
  justificado por PR (salvo FR-015). El gate MUST aplicar desde su activación a todas las versiones
  y ampliaciones, sin periodo de solo aviso.

**Pruebas de la herramienta**

- **FR-016**: `just check` MUST dejar de compilar y probar los paquetes de `testdata`; esa cobertura
  queda en el E2E.
- **FR-017**: El E2E del repositorio MUST probar arm64 en una sola suite y amd64 en todas las suites
  del proyecto de prueba; el E2E del nivel 2 MUST seguir la misma regla; el E2E del sitio MUST probar
  solo amd64.
- **FR-018**: El proyecto de prueba MUST incluir un paquete de nivel 1 sintético (binario estático
  mínimo publicado como `tar.gz` con un archivo de checksums `SHA256SUMS` —el esquema admite un
  formato por manifiesto; el `zip` lo ejerce el canario—, servido por un servidor local durante la
  prueba) que reemplace en los E2E a los paquetes reales salvo un canario (bob).
- **FR-019**: Todos los escenarios E2E existentes MUST conservarse; la reducción MUST ser de amplitud
  (suites × arquitecturas, paquetes reales), no de escenarios.

**Notificaciones**

- **FR-020**: El paso de respaldo del workflow de `main` MUST abrir o actualizar su issue salvo que
  `ci main` ya haya informado un fallo en la misma etapa en que terminó la ejecución; un fallo
  posterior en otra etapa sin informe MUST notificarse.
- **FR-021**: Toda etapa global que abra issues (incluida `generate`) MUST cerrarlos cuando una
  ejecución posterior la pase, con un comentario que enlace la ejecución.

### Key Entities

- **Ampliación**: versión publicada, suites o arquitecturas agregadas, combinaciones nuevas a
  compilar o probar; se deriva del estado firmado y la configuración en cada ejecución.
- **Procedencia de una versión ampliada**: la procedencia anterior sin cambios más las
  combinaciones nuevas, cada atestación con el run que la produjo.
- **Conjunto de construcción**: lista de rutas de la herramienta, versionada con ella.
- **Decisión de reconstrucción**: versiones anterior y nueva de la herramienta, rutas cambiadas,
  etiqueta `rebuild-all`, resultado (reconstruir todo / solo validar) y motivo.
- **Paquete sintético de prueba**: binario mínimo con sus archivos de release y checksums, servido en
  local.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Ampliar ghostty a una suite nueva publica en menos de 45 minutos de reloj desde el
  push, y el job de publicación de la PC dura menos de 20 minutos (hoy supera 2 horas).
- **SC-002**: En una ampliación, el número de compilaciones de nivel 2 es exactamente
  2 × |combinaciones nuevas| (suite nueva × arquitecturas del paquete, unida a suites publicadas ×
  arquitectura nueva, sin duplicados), y la PC no compila nada.
- **SC-003**: Una PR que solo sube `debfactory.version` sin cambios de construcción termina en menos
  de 10 minutos (hoy ~30) sin compilar ningún paquete.
- **Sustituido por [specs/012-rebuild-on-demand](../012-rebuild-on-demand/spec.md) (FR-002–FR-006)**: solo la etiqueta `rebuild-all` compara todo lo publicado; un cambio de construcción, de configuración o una diferencia no calculable solo avisan. Afecta a SC-004.
- **SC-004**: El 100 % de las PR con cambios de construcción o con `rebuild-all` reconstruyen y
  comparan todo lo publicado (comprobado por prueba).
- **SC-005**: Ghostty, lazygit, uv y los demás paquetes publicados pasan lintian con la política
  vigente; un error de lintian de prueba en nivel 2 falla el 100 % de las veces.
- **SC-006**: `just tool-install` termina en 15 minutos o menos en la PC del mantenedor (hoy ~38),
  con el mismo número de escenarios E2E.
- **SC-007**: Durante un mes de operación, cada fallo de `main` produce como máximo un issue, y
  ningún issue de etapa global queda abierto después de que la etapa vuelve a pasar.
- **SC-008**: Ningún sha256 publicado cambia por esta fase.

## Assumptions

- **Constitución**: la 1.12.0 cubre esta fase; no se espera enmienda. Dar por buenas las suites ya
  publicadas a partir del estado firmado es coherente con el principio VII (lo publicado está
  firmado y auditado) y la verificación independiente de la PC se mantiene para todo artefacto nuevo.
- El comportamiento actual verificado en el código: las ampliaciones van por el flujo local de la PC,
  que compila el paquete completo y prueba todas sus arquitecturas; para el nivel 1 la prueba ya se
  limita a la suite nueva.
- La decisión selectiva se basa en rutas, no en análisis del código: es conservadora (cualquier
  cambio en el conjunto reconstruye todo).
- Las etiquetas de PR solo las puede poner quien tiene permiso de triage o escritura; hoy, solo el
  mantenedor.
- Los tiempos de referencia son los de la PC del mantenedor y los runners estándar gratuitos de
  GitHub observados en la fase 009.
- El canario bob se elige por ser el paquete real más pequeño; si deja de publicarse se cambia por
  otro paquete pequeño de nivel 1.
- La fase no cambia el formato de los manifiestos ni del lockfile.
