# Feature Specification: Nivel 2 para programas en Go

**Feature Branch**: `013-go-source-builds`

**Created**: 2026-12-10

**Status**: Draft

**Input**: User description: "Soporte de Go en nivel 2: compilar desde el fuente programas en Go
con el toolchain oficial verificado y sus módulos verificados contra go.sum, sin red, con el gate de
licencias por módulo, para empaquetar lazysql sin la telemetría de su binario oficial (constitución
1.17.0, principio II)."

## Contexto

La constitución 1.17.0 deja al mantenedor elegir el nivel 2 para cualquier paquete, con su
justificación. El primer caso es lazysql: su binario oficial trae un endpoint de telemetría
compilado y activado por defecto, y el código fuente no lo trae. Compilado desde el fuente, no
envía nada.

Hoy el nivel 2 solo sabe obtener las dependencias de Zig (fase 009, usada por ghostty): toolchain
de upstream verificado, cierre de dependencias verificado contra los hashes que declara upstream,
un componente del paquete fuente con esas dependencias, gate de licencias por dependencia y
compilación sin red. Go necesita lo mismo con sus propias reglas: el toolchain de go.dev y los
módulos fijados en `go.sum`.

lazysql 0.7.0 tiene 66 módulos (17 directos y 49 indirectos): drivers de PostgreSQL, MySQL, SQL
Server y ClickHouse, SQLite en Go puro, la interfaz de terminal y bibliotecas de apoyo. Todo se
compila sin CGO.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Publicar un programa en Go compilado desde el fuente (Priority: P1)

El mantenedor declara lazysql como paquete de nivel 2: el tarball del release, el toolchain de Go
y la carpeta `debian/` con las opciones de compilación. La herramienta verifica el toolchain y
todos los módulos, compila sin red dos veces en cada suite y arquitectura no excluida, y publica el
paquete fuente y los binarios como cualquier paquete de nivel 2.

**Why this priority**: es lo que pidió el mantenedor y lo que hace posible lazysql sin
telemetría.

**Independent Test**: un paquete de prueba en Go con al menos un módulo externo se construye en
una suite y arquitectura; las dos compilaciones dan el mismo `.deb`, y el binario no contiene nada
que se haya bajado durante la compilación.

**Acceptance Scenarios**:

1. **Given** el manifiesto de lazysql con su toolchain y sus módulos en el lockfile, **When** se
   compila, **Then** el toolchain y cada módulo se verifican contra el lockfile y contra los hashes
   de `go.sum` de upstream antes de compilar, y la compilación corre sin red.
2. **Given** las dos compilaciones de una suite y arquitectura, **When** terminan, **Then** sus
   `.deb` son idénticos byte a byte (principio VII).
3. **Given** un módulo cuyo contenido no da el hash de `go.sum`, o un toolchain con otro sha256,
   **When** se prepara la versión, **Then** falla antes de compilar, nombrando el módulo o el
   toolchain y los dos valores.
4. **Given** un módulo que el build necesita y no está entre los verificados, **When** se compila
   sin red, **Then** la compilación falla (falla cerrado).

---

### User Story 2 - Licencias de todos los módulos (Priority: P1)

Cada módulo que entra en el paquete fuente pasa el gate de licencias con las mismas reglas que las
dependencias de Zig: texto de licencia en su árbol, licencia permitida o excepción declarada en el
manifiesto, y lista de licencias en `debian/copyright`.

**Why this priority**: el principio IV nunca se relaja; sin esto no se puede publicar.

**Independent Test**: el paquete de prueba con un módulo sin licencia, o con una licencia fuera de
la lista, falla antes de compilar; con la excepción declarada, pasa.

**Acceptance Scenarios**:

1. **Given** un módulo con licencia permitida, **When** corre el gate, **Then** pasa y su licencia
   aparece en `debian/copyright`.
2. **Given** un módulo sin texto de licencia o con una licencia no permitida, **When** corre el
   gate, **Then** la versión falla antes de compilar, nombrando el módulo.
3. **Given** una excepción del manifiesto que no corresponde a ningún módulo, **When** se valida,
   **Then** falla.

---

### User Story 3 - Cualquiera recompila el paquete fuente (Priority: P2)

Un tercero baja el paquete fuente publicado, que contiene el código de upstream, el componente con
los módulos y la carpeta `debian/`, y sigue la guía de recompilación: obtiene el toolchain
declarado, lo verifica y compila sin red, y obtiene el mismo `.deb` que el publicado.

**Why this priority**: es la garantía de transparencia del principio VII; la guía ya existe para
Zig y se amplía.

**Independent Test**: la prueba automática de la guía de recompilación pasa con el paquete de
prueba en Go.

**Acceptance Scenarios**:

1. **Given** el paquete fuente publicado de un paquete en Go, **When** se sigue la guía, **Then** la
   compilación sin red produce un `.deb` con el mismo sha256 que el publicado.

---

### User Story 4 - Nuevas versiones sin trabajo manual (Priority: P2)

El detector de versiones propone la versión nueva de lazysql; `debfactory lock` recalcula los
módulos y el toolchain si cambiaron, y el PR se construye como cualquier otro.

**Why this priority**: lazysql publica versiones cada pocas semanas; sin esto, cada versión sería
trabajo manual (principio VIII).

**Independent Test**: subir la versión del paquete de prueba con un módulo nuevo en `go.sum` y
ejecutar `lock` actualiza el lockfile; el build verifica el módulo nuevo.

**Acceptance Scenarios**:

1. **Given** una versión nueva con módulos distintos, **When** se ejecuta `lock`, **Then** el
   lockfile registra el componente nuevo y los módulos cambiados se verifican contra el `go.sum`
   nuevo.
2. **Given** una versión nueva que exige un Go más reciente que el declarado en el manifiesto,
   **When** se prepara, **Then** falla con un mensaje que dice qué versión de Go pide upstream.

---

### Edge Cases

- Un módulo que `go.sum` lista pero del que el programa no importa nada (p. ej. solo lo usan las
  pruebas de otra dependencia): no entra en el paquete fuente ni pasa el gate. Un paquete que solo
  se compila en Windows o macOS sí entra, porque Go no distingue plataformas al vendorizar; pasa el
  gate como los demás (más estricto, no menos).
- Un módulo que upstream reemplaza por una ruta local (`replace ./x`): se toma del árbol del fuente,
  que ya está verificado contra el tag.
- Un módulo con varias licencias en su árbol (p. ej. el código y unos datos con licencias
  distintas): cada licencia detectada pasa por el gate como hoy.
- El toolchain de Go que pide upstream (`go` o `toolchain` en `go.mod`) es más nuevo que el
  declarado: falla al preparar la versión, sin intentar bajar otro toolchain por su cuenta.
- La compilación intenta descargar algo (un módulo faltante o un toolchain distinto): la red está
  cortada y la variable que impide cambiar de toolchain está fija; falla.
- Un programa en Go sin módulos externos (o solo con reemplazos locales) no declara `deps`. No hay
  componente de módulos, y la compilación sin red y el toolchain fijo siguen aplicando.
- El programa necesita CGO: queda fuera del alcance de esta fase; el manifiesto lo declara en su
  `debian/rules` y la falta de dependencias de compilación de C la detecta la propia compilación.

## Requirements *(mandatory)*

### Functional Requirements

**Toolchain**

- **FR-001**: Un manifiesto de nivel 2 MUST poder declarar el toolchain oficial de Go (versión y
  URL de go.dev por arquitectura), igual que el de Zig; su sha256 por arquitectura MUST quedar en
  el lockfile y verificarse antes de usarlo, junto con la firma o el checksum que publica upstream.
- **FR-002**: La compilación MUST usar solo el toolchain declarado y MUST NOT poder cambiarlo por
  otro durante la compilación (el mecanismo de Go que baja un toolchain distinto queda
  desactivado).
- **FR-003**: Si la versión mínima de Go que pide upstream es más nueva que la declarada, la
  preparación de la versión MUST fallar diciendo qué versión pide.

**Módulos**

- **FR-004**: El gestor de dependencias `go` MUST obtener, en un entorno aislado y con el toolchain
  verificado, el conjunto estándar de Go para compilar sin red (el que produce su orden de
  "vendorizar": los paquetes que importan el programa y sus pruebas, en cualquier plataforma, sin
  las pruebas de las dependencias), y exigir que cada módulo dé exactamente el hash que fija
  `go.sum` de upstream. Los módulos de `go.sum` que no aportan ningún paquete a ese conjunto MUST NOT
  incluirse.
  Nota: ampliado a Rust (gestor `cargo`) en specs/014.
- **FR-005**: Los módulos verificados MUST ir en un componente propio del paquete fuente, como el de
  Zig, y su sha256 MUST quedar en el lockfile. Generarlo es una orden explícita (`lock`), nunca el
  build; cualquier diferencia posterior MUST hacer fallar la versión.
- **FR-006**: La compilación MUST usar solo los módulos de ese componente, sin red, y MUST fallar si
  falta alguno (falla cerrado).
- **FR-007**: El componente de módulos MUST ser reproducible: el mismo `go.sum` y el mismo
  toolchain dan el mismo archivo, byte a byte.

**Licencias**

- **FR-008**: Cada módulo del componente MUST pasar el gate de licencias con las reglas de la fase
  009 (FR-027): texto de licencia en su árbol, licencia permitida o excepción
  (`license_exceptions` con el módulo como dependencia), y su licencia listada en
  `debian/copyright`, que escribe el mantenedor (como en la fase 009) a partir de la lista de
  licencias por módulo que imprime `lock`, y que se revisa en el PR.

**Compilación y publicación**

- **FR-009**: Las opciones de compilación (rutas de paquete, `ldflags`, etiquetas de compilación)
  MUST vivir en la carpeta `debian/` del paquete; la herramienta MUST NOT tener casos especiales
  por paquete (principio I).
- **FR-010**: La doble compilación, el lintian del `.dsc` y de los `.deb`, la prueba de
  instalación, la compilación hospedada (fase 009) y la verificación de la PC MUST funcionar con
  paquetes en Go igual que con los de Zig.
- **FR-011**: La guía de recompilación de nivel 2 MUST cubrir el caso de Go, y una prueba
  automática MUST seguirla con un paquete de prueba en Go.
- **FR-012**: La procedencia publicada de cada versión (el informe de cadena de suministro que ya
  registra el toolchain y las dependencias de Zig) MUST registrar el toolchain de Go y el resultado
  de la verificación de los módulos, para que el sitio la muestre como hoy.

**Compatibilidad**

- **FR-013**: Los paquetes de nivel 1 y ghostty (nivel 2 con Zig) MUST seguir construyéndose sin
  cambios en sus manifiestos ni en sus `.deb`.
- **FR-014**: Agregar otro programa en Go de nivel 2 MUST NOT requerir cambios en la herramienta:
  basta su manifiesto, su lockfile y su carpeta `debian/`.

### Key Entities

- **Toolchain de Go**: versión, URL oficial por arquitectura, sha256 en el lockfile y firma o
  checksum de upstream.
- **Módulo**: ruta, versión, hash de `go.sum`, licencias detectadas. Solo los que aportan algún
  paquete al conjunto vendorizado.
- **Componente de módulos**: archivo del paquete fuente con todos los módulos verificados; su
  sha256 en el lockfile.
- **Excepción de licencia de un módulo**: la misma entidad de la fase 009, con la ruta del módulo
  como dependencia.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: lazysql 0.7.0 se publica en nivel 2 para amd64 y arm64 en todas las suites
  configuradas no excluidas, con las dos compilaciones idénticas en cada combinación.
- **SC-002**: El binario publicado de lazysql no contiene la dirección del colector de telemetría
  ni muestra el aviso de telemetría al abrirse.
- **SC-003**: El 100 % de los módulos de lazysql que entran en el paquete fuente pasan el gate de
  licencias, con licencia permitida o excepción declarada.
- **SC-004**: Un tercero que sigue la guía obtiene, desde el paquete fuente publicado y sin red, un
  `.deb` con el mismo sha256 que el publicado.
- **SC-005**: Una versión nueva de lazysql se prepara con `lock` y un PR, sin cambios en la
  herramienta ni pasos manuales más allá de revisar el PR.
- **SC-006**: Los paquetes existentes (nivel 1 y ghostty) se reconstruyen con el mismo sha256 que el
  publicado tras integrar la fase.

## Assumptions

- Esta fase cubre programas en Go sin CGO. Un programa con CGO podría funcionar declarando sus
  dependencias de compilación de C en `debian/control`, pero no se prueba ni se promete aquí.
- go.dev publica el sha256 de cada toolchain y una firma; se usan como en el toolchain de Zig. El
  detalle de qué firma y con qué llave se decide en el plan.
- El cierre de módulos es el conjunto vendorizado de Go, no todo `go.sum`: es lo que necesita una
  compilación sin red, y el gate de licencias cubre todo lo que puede entrar en el binario (con
  algo de más: paquetes de otras plataformas y de las pruebas del programa).
- La compilación de Go es reproducible con las opciones habituales (rutas recortadas, sin datos del
  control de versiones, `ldflags` fijas); si no lo fuera en algún caso, la doble compilación lo
  detecta y la versión no se publica.
- El manifiesto de lazysql, su `debian/` y sus excepciones de licencia se hacen en `packages`
  después de integrar esta fase; aquí se usa un paquete de prueba en Go.
- La telemetría y la autoactualización de lazysql dependen de lo que su `debian/rules` pase en
  `ldflags`; esa decisión es del manifiesto de lazysql, no de la herramienta.
