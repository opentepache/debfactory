# Feature Specification: Estadísticas de descargas por paquete

**Feature Branch**: `018-download-stats`

**Created**: 2026-12-27

**Status**: Draft

**Input**: User description: "Estadísticas de descargas por paquete, medidas en el hosting sin
telemetría en los paquetes ni en las máquinas de los usuarios. Una orden diaria recoge cuántas veces
se bajó cada .deb del pool, lo cruza con el estado publicado y guarda en la PC solo totales por día,
paquete, versión y arquitectura (sin IP ni identificadores). Primera entrega: informe privado para
el mantenedor (más usados, sin descargas, tendencia, por versión). Los datos se diseñan desde ya
para publicarse después en el sitio: total de descargas del repositorio y total de cada paquete.
Descarga no es uso; los totales pueden ser estimados; se excluyen bots y pruebas propias; un hueco
se recupera mientras el hosting conserve los datos y nunca se cuenta dos veces."

## Contexto

Hoy nadie sabe qué paquetes de OpenTepache se usan. El mantenedor decide qué agregar, mantener o
retirar sin datos, y quien visita el sitio no puede ver si un paquete lo usa alguien más.

Cada `.deb` publicado tiene una dirección única e inmutable, así que contar cuántas veces se
descarga esa dirección dice qué paquete, versión y arquitectura se bajó. El hosting ya cuenta las
peticiones: no hace falta cambiar los paquetes, el repositorio ni la configuración de los usuarios.

La fase tiene dos entregas. La primera recoge los totales y da un informe privado al mantenedor. La
segunda publica en el sitio el total de descargas del repositorio y el de cada paquete. Los totales
públicos salen de los mismos datos, de modo que el contador público arranca con lo recogido desde el
primer día.

**Una descarga no es un usuario.** Una persona con tres equipos suma tres, y cada actualización suma
otra. Un paquete con muchas versiones acumula más descargas con el mismo número de usuarios.

## Clarifications

### Session 2026-12-27

- Q: Si el hosting no permite separar las descargas hechas con APT de las de bots y navegadores, ¿se publican igual los totales en el sitio? → A: No; solo queda el informe privado, marcado como «sin filtrar».
- Q: ¿Qué muestra la página de un paquete con muy pocas descargas? → A: Nada hasta que llegue a 100; desde ahí, el número exacto. Las descargas ocultas sí suman en el total del repositorio.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Recoger los totales de cada día sin perder ni repetir ninguno (Priority: P1)

El mantenedor quiere que cada día se guarden solos los totales de descargas de los días ya
terminados, para tener un historial más largo que el del hosting.

**Why this priority**: el hosting borra sus datos pasado un plazo. Lo que no se recoja a tiempo se
pierde para siempre, también para el contador público.

**Independent Test**: con un hosting simulado, se recogen varios días, se repite la recogida y se
simula una pausa; los totales guardados coinciden con los servidos y no cambian al repetir.

**Acceptance Scenarios**:

1. **Given** un día terminado con 12 descargas de un `.deb` publicado, **When** corre la recogida,
   **Then** queda guardado un total de 12 para ese día, paquete, versión y arquitectura.
2. **Given** un día ya recogido, **When** la recogida vuelve a correr, **Then** los totales de ese
   día no se duplican.
3. **Given** la PC apagada 5 días, **When** corre la recogida, **Then** recoge los 5 días que faltan.
4. **Given** una pausa más larga que el plazo del hosting, **When** corre la recogida, **Then**
   recoge lo disponible y registra los días perdidos como «sin datos», no como cero.
5. **Given** un fallo del hosting a mitad de la recogida, **When** termina, **Then** ningún día queda
   a medias, y la siguiente recogida lo completa.
6. **Given** el día en curso, **When** corre la recogida, **Then** no lo guarda, porque no ha
   terminado.

---

### User Story 2 - Informe privado para decidir qué mantener (Priority: P1)

El mantenedor pide un informe de un periodo y ve qué paquetes se bajan más, cuáles no se bajan y
cómo cambian.

**Why this priority**: es el primer uso real de los datos y permite comprobar que son creíbles antes
de publicarlos.

**Independent Test**: con un historial de ejemplo, el informe da los totales, el orden y la lista de
paquetes sin descargas esperados.

**Acceptance Scenarios**:

1. **Given** un historial de 30 días, **When** pide el informe, **Then** ve el total del repositorio
   y los paquetes ordenados por descargas, con la comparación con los 30 días anteriores.
2. **Given** un paquete publicado sin descargas en el periodo, **When** pide el informe, **Then**
   aparece en una lista aparte de paquetes sin descargas.
3. **Given** un paquete con muchas versiones en el periodo, **When** pide el informe de ese paquete,
   **Then** ve el total por versión y arquitectura, y cuántas versiones se publicaron.
4. **Given** días sin datos o totales estimados en el periodo, **When** pide el informe, **Then** lo
   dice junto a los totales.
5. **Given** menos historial que el necesario para comparar, **When** pide el informe, **Then**
   indica que no hay comparación, en lugar de mostrar un crecimiento falso.

---

### User Story 3 - Totales públicos en el sitio (Priority: P2, segunda entrega)

Quien visita el sitio ve el total de descargas del repositorio y, en cada paquete, su total, con la
fecha desde la que se cuenta.

**Why this priority**: da confianza a quien llega y muestra qué paquetes interesan. Depende de que
los datos de las historias 1 y 2 sean fiables.

**Independent Test**: con un historial de ejemplo, los totales del sitio coinciden con los del
informe privado para el mismo corte y no hay ningún otro dato de descargas.

**Acceptance Scenarios**:

1. **Given** el historial recogido, **When** se genera el sitio, **Then** la portada muestra el total
   del repositorio y cada página de paquete con 100 descargas o más muestra el suyo, ambos con
   «desde <fecha>».
2. **Given** un paquete retirado, **When** se genera el sitio, **Then** sus descargas siguen contando
   en el total del repositorio, aunque ya no tenga página.
3. **Given** una versión que el repositorio ya no conserva, **When** se genera el sitio, **Then** sus
   descargas siguen en el total del paquete.
4. **Given** que la recogida falla, **When** se genera el sitio, **Then** se publica con los últimos
   totales conocidos y la publicación de paquetes no se detiene.
5. **Given** un paquete con 99 descargas o menos (o ninguna), **When** se genera el sitio, **Then**
   su página no muestra ningún total ni un aviso, y esas descargas sí suman en el del repositorio.

### Edge Cases

- **Descarga de un `.deb` que ya no está en el estado** (versión purgada o paquete retirado): se
  atribuye a su paquete y versión con el historial del estado publicado.
- **Dirección del pool que no corresponde a ningún `.deb` conocido**: cuenta aparte como
  «desconocida», visible en el informe; nunca se atribuye a un paquete ni entra en los totales
  públicos.
- **Descargas parciales, repetidas o fallidas**: solo cuenta una respuesta completa y correcta. Una
  descarga reanudada puede no contarse; se prefiere contar de menos.
- **Mismo `.deb` para varias suites**: se cuenta una vez y la suite no se deduce. En los paquetes
  compilados por suite, la versión ya la indica.
- **Archivos que no son `.deb`** (índices, fuentes, páginas): no cuentan.
- **Un pico anormal** (un espejo que copia el repositorio, un programa que baja en bucle): el
  informe señala el día y el paquete; no se corrige a mano.
- **Se pierde el historial de la PC**: se restaura de la copia; los días posteriores a la copia se
  recogen otra vez si el hosting aún los tiene.

## Requirements *(mandatory)*

### Functional Requirements

**Recogida**

- **FR-001**: El sistema MUST obtener del hosting, para cada día terminado (UTC), cuántas veces se
  descargó completo cada `.deb` del repositorio.
- **FR-002**: El sistema MUST atribuir cada descarga a su paquete, versión y arquitectura con el
  estado publicado, incluidas las versiones purgadas y los paquetes retirados que se publicaron
  alguna vez.
- **FR-003**: Volver a recoger un día MUST NOT sumar sus descargas otra vez.
- **FR-004**: Cada recogida MUST incluir todos los días pendientes que el hosting todavía conserve.
  Un día que ya no se pueda recuperar MUST quedar registrado como «sin datos».
- **FR-005**: Un día MUST guardarse completo o no guardarse.
- **FR-006**: La recogida MUST correr sola una vez al día en la PC de publicación, y el mantenedor
  MUST poder lanzarla con una sola orden documentada.
- **FR-007**: Un fallo de la recogida MUST NOT detener ni retrasar la publicación de paquetes. Si
  los días pendientes se acercan al plazo de conservación del hosting, el sistema MUST avisar al
  mantenedor con al menos 7 días de margen.

**Qué cuenta**

- **FR-008**: Los totales MUST contar solo las descargas hechas por gestores de paquetes de la
  familia APT. Las demás (navegadores, bots, pruebas propias que se identifican como tales) MUST
  guardarse en un total aparte, visible solo en el informe privado.
- **FR-009**: Si el hosting no permite distinguir el programa que descarga, los totales MUST
  marcarse como «sin filtrar» y MUST NOT publicarse en el sitio, ni siquiera con un aviso. El
  informe privado funciona igual. Si más adelante el hosting lo permite, el total público MUST
  empezar en el primer día filtrado, sin sumar los días sin filtrar.
- **FR-010**: Si el hosting da totales estimados, el dato MUST guardarse marcado como estimado.

**Privacidad**

- **FR-011**: El sistema MUST NOT pedir, guardar ni mostrar direcciones IP, países, identificadores
  de equipo ni ningún otro dato por persona o por petición: solo totales diarios.
- **FR-012**: Los paquetes y los equipos de los usuarios MUST NOT enviar nada para esta función, y
  la configuración del repositorio MUST NOT cambiar.
- **FR-013**: La credencial del hosting MUST ser de solo lectura y limitada a las estadísticas de
  esta zona, MUST existir solo en la PC de publicación y MUST NOT aparecer en registros, informes ni
  repositorios.

**Informe privado (primera entrega)**

- **FR-014**: El mantenedor MUST poder pedir un informe de un periodo (por defecto, los últimos 30
  días con datos) con el total del repositorio, los paquetes ordenados por descargas, la comparación
  con el periodo anterior y los paquetes sin descargas.
- **FR-015**: El mantenedor MUST poder pedir el detalle de un paquete: totales por versión y
  arquitectura, y número de versiones publicadas en el periodo.
- **FR-016**: El informe MUST decir qué días no tienen datos, si los totales son estimados o sin
  filtrar, y cuántas descargas son «desconocidas».
- **FR-017**: El informe MUST poder obtenerse también en un formato que otro programa pueda leer.

**Totales públicos (segunda entrega)**

- **FR-018**: El sitio MUST mostrar el total acumulado de descargas del repositorio y el de cada
  paquete publicado, con la fecha desde la que se cuenta y la aclaración de que son descargas, no
  usuarios. El total de un paquete MUST mostrarse solo desde 100 descargas acumuladas; por debajo,
  ni el número ni el hecho de que no llega al mínimo aparecen en los datos públicos.
- **FR-019**: Los datos públicos MUST contener solo esos totales acumulados y esa fecha. El detalle
  por día, versión o arquitectura MUST NOT publicarse.
- **FR-020**: El total del repositorio MUST incluir los paquetes retirados y las versiones purgadas.
  Un total público MUST NOT bajar de una publicación a la siguiente, salvo por una corrección
  explicada.
- **FR-021**: El sitio MUST obtener los totales de su propio hosting al generarse, sin recursos de
  terceros ni seguimiento de visitantes (specs/006, FR-021).
- **FR-022**: El sitio MUST explicar en su texto qué se cuenta, qué no y que no se guardan datos de
  las personas.

**Conservación**

- **FR-023**: El historial MUST conservarse sin límite de tiempo y poder copiarse solo, después de
  cada recogida, a un almacenamiento privado fuera de la PC. Sin esa copia configurada, la recogida
  MUST avisarlo.
- **FR-024**: Desde la primera entrega, el historial MUST bastar para calcular los totales de
  FR-018 sin volver a consultar al hosting.
- **FR-025**: El hosting del que se leen las estadísticas MUST configurarse, no quedar fijo. Sin esa
  configuración, la función queda apagada y todo lo demás sigue igual.

### Key Entities

- **Total diario**: descargas de un día (UTC) para un paquete, versión y arquitectura; indica si es
  de clientes APT o de otros, y si es estimado o sin filtrar.
- **Día recogido**: fecha y resultado: completo o «sin datos».
- **Total acumulado**: suma de los totales diarios de clientes APT de un paquete, o del repositorio,
  desde la fecha de inicio. Es lo único que se publica.
- **Descarga desconocida**: dirección del pool que no corresponde a ningún `.deb` publicado.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Tras 30 días en marcha, el 100 % de los días terminados está recogido o marcado como
  «sin datos», sin ninguna acción del mantenedor.
- **SC-002**: Repetir la recogida de los mismos días 10 veces deja los totales idénticos.
- **SC-003**: Una interrupción de hasta 3 semanas no pierde ningún día.
- **SC-004**: Al menos el 99 % de las descargas de `.deb` queda atribuido a un paquete y versión.
- **SC-005**: El mantenedor obtiene el informe con una sola orden, en menos de 5 segundos, y puede
  nombrar los 10 paquetes más descargados y los que no se descargan.
- **SC-006**: Una revisión de todo lo guardado y publicado no encuentra ningún dato por persona,
  equipo o petición.
- **SC-007**: En la segunda entrega, el 100 % de los totales del sitio coincide con el informe
  privado para la misma fecha de corte.
- **SC-008**: Con las estadísticas del hosting caídas, la publicación de paquetes y el sitio
  terminan bien.

## Assumptions

- **Hosting actual**: Cloudflare ofrece totales de peticiones por dirección en todos sus planes y
  los conserva al menos 31 días. Qué campos permite el plan de la zona (en especial, el programa que
  descarga) se comprueba en la investigación del plan, antes de escribir código.
- **Identificación de clientes**: APT se identifica al descargar, pero cualquiera puede imitarlo.
  Los totales son orientativos, no una medida a prueba de manipulación.
- **Pruebas propias con APT**: las que instalen desde el repositorio público con APT no se
  distinguen de un usuario. Se considera un sesgo pequeño y se documenta.
- **Inicio**: el contador empieza en el primer día que el hosting todavía conserve al activarlo. Las
  descargas anteriores no se estiman.
- **Frescura de los totales públicos**: se actualizan con la regeneración periódica del sitio, sin
  publicaciones extra; van con un día de retraso como mínimo, porque solo cuentan días terminados.
- **Relación con specs/006**: esa fase dejó fuera de alcance las estadísticas de descargas. Esta las
  incorpora sin cambiar su FR-021.
- **Fuera de alcance**: contar usuarios o equipos únicos, países, visitas al sitio, descargas desde
  los releases de upstream, gráficas públicas y clasificaciones públicas de paquetes.
- **Dependencias**: el estado publicado y su historial (fases 002 y 004), el generador del sitio
  (fase 011) para la segunda entrega, y una credencial de solo lectura que crea el mantenedor.
