# Feature Specification: Nivel 2 para programas en Rust

**Feature Branch**: `014-rust-source-builds`

**Created**: 2026-12-13

**Status**: Draft

**Input**: User description: "Nivel 2 para programas en Rust (cargo): que el nivel 2 pueda compilar
desde el fuente programas Rust, con un gestor de dependencias `cargo`, como la fase 013 hizo con Go
y la 009 con Zig." Paquete de referencia: Zellij, compilado con las bibliotecas del sistema (cambio
del 2026-12-13; el primer borrador usaba Strata).

## Contexto

El nivel 2 ya sabe obtener las dependencias de Zig (fase 009, ghostty) y de Go (fase 013, lazysql):
toolchain oficial verificado, cierre de dependencias verificado contra los hashes que declara
upstream, un componente del paquete fuente con esas dependencias, gate de licencias por dependencia
y compilación sin red. Rust necesita lo mismo con sus reglas: el toolchain de rust-lang.org y los
crates fijados en `Cargo.lock`.

El paquete de referencia es **Zellij** (zellij-org/zellij, multiplexor de terminal, MIT), que no
está en Debian ni en Ubuntu. Su binario oficial no se puede publicar en nivel 1: lleva embebidos
curl, OpenSSL y SQLite, que Debian ya tiene como bibliotecas. Desde el fuente, upstream permite
enlazar curl del sistema (sin la feature `vendored_curl`) y SQLite del sistema (con la variable de
compilación que documenta su crate), sin tocar el código.

La versión de referencia es la 0.46.1. Su `Cargo.lock` tiene 677 paquetes: 656 de crates.io y 21 del
propio árbol; pide Rust 1.95. Tiene dos particularidades que la fase debe cubrir:

- **Dos compilaciones en una**: once plugins de Zellij se compilan a WebAssembly (objetivo
  `wasm32-wasip1`) y se incluyen dentro del binario. Hace falta, además del toolchain para Linux, la
  biblioteca estándar de Rust para ese objetivo, y los crates de esa compilación también entran al
  cierre.
- **Binarios precompilados en el fuente de upstream**: el tarball trae esos plugins ya compilados
  (`zellij-utils/assets/plugins/*.wasm`, 27 MB). No se pueden usar: se regeneran desde su fuente en
  la compilación.

`cargo vendor` copia **todos** los crates del `Cargo.lock`, sin mirar features ni plataformas. En
Zellij eso metería en el paquete fuente 196 crates que no se compilan (Windows, macOS, la copia de
curl y OpenSSL) y archivos precompilados de Windows. El paquete fuente solo puede llevar lo que la
compilación necesita.

Se evaluó antes Strata (lgse/strata): su binario oficial enlaza UnRAR (no libre) y trae un
actualizador. Compila sin los dos, pero la interfaz que usa (Rune) mete en el binario un módulo
WebAssembly precompilado sin su fuente, y es un proyecto muy reciente y poco usado. Queda descartado
por ahora; lo que se aprendió con él está en el research.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Publicar un programa en Rust compilado desde el fuente (Priority: P1)

El mantenedor declara Zellij como paquete de nivel 2: el tarball del release, el toolchain de Rust
(con la biblioteca estándar de WebAssembly para los plugins) y la carpeta `debian/` con las opciones
de compilación (curl y SQLite del sistema). La herramienta verifica el toolchain y todos los crates, compila sin red dos veces en
cada suite y arquitectura no excluida, y publica el paquete fuente y los binarios como cualquier
paquete de nivel 2.

**Why this priority**: es lo que pidió el mantenedor y lo que hace posible publicar Zellij sin
copias embebidas de bibliotecas que Debian ya tiene.

**Independent Test**: un paquete de prueba en Rust con al menos un crate de crates.io y uno de git
se construye en una suite y arquitectura; las dos compilaciones dan el mismo `.deb`, y nada se baja
durante la compilación.

**Acceptance Scenarios**:

1. **Given** el manifiesto de Zellij con su toolchain y sus crates en el lockfile, **When** se
   compila, **Then** el toolchain y cada crate se verifican contra el lockfile y contra los hashes de
   `Cargo.lock` de upstream antes de compilar, y la compilación corre sin red.
2. **Given** las dos compilaciones de una suite y arquitectura, **When** terminan, **Then** sus
   `.deb` son idénticos byte a byte (principio VII).
3. **Given** un crate cuyo contenido no da el checksum de `Cargo.lock`, un crate git cuyo árbol no
   corresponde al commit fijado, o un toolchain con otro sha256, **When** se prepara la versión,
   **Then** falla antes de compilar, nombrando el crate o el toolchain y los dos valores.
4. **Given** un crate que el build necesita y no está entre los verificados, **When** se compila sin
   red, **Then** la compilación falla (falla cerrado).
5. **Given** el binario de Zellij publicado, **When** se inspecciona, **Then** enlaza curl y SQLite
   del sistema y no contiene copias embebidas que lintian detecte.

---

### User Story 2 - El paquete fuente solo lleva lo que se compila (Priority: P1)

El componente de crates solo contiene los crates que necesitan las compilaciones que declara el
paquete: para Linux (amd64 y arm64) y, si las hay, para objetivos adicionales como WebAssembly, cada
una con sus features. Los crates de otras plataformas y los que solo activa una feature desactivada
(como la copia de curl en Zellij) no entran. Tampoco entra ningún binario precompilado que la
compilación use: los archivos de prueba o de otras plataformas se quitan con un motivo declarado, y
los que upstream trae ya compilados en su fuente se regeneran.

**Why this priority**: sin esto, el paquete fuente distribuiría código que no se compila y binarios
precompilados, y el binario no correspondería al fuente (principios IV y VII).

**Independent Test**: el paquete de prueba tiene una dependencia solo para Windows y otra detrás de
una feature desactivada; ninguna de las dos aparece en el componente ni pasa por el gate, y la
compilación sin red funciona igual.

**Acceptance Scenarios**:

1. **Given** Zellij compilado sin `vendored_curl`, **When** se genera el componente, **Then** el
   código de curl (`curl-sys` con su copia) y de OpenSSL (`openssl-src`) no está en él.
2. **Given** los crates solo para Windows o macOS del `Cargo.lock`, **When** se genera el componente,
   **Then** no están en él.
3. **Given** una dependencia que se quitó del componente pero que la compilación sí necesita,
   **When** se compila sin red, **Then** falla (falla cerrado, no se baja nada).
4. **Given** los plugins precompilados del tarball de Zellij, declarados como regenerados, **When**
   se compila, **Then** se borran antes de compilar y el binario lleva los compilados desde su
   fuente; si la compilación no los regenerara, falla.
5. **Given** un binario precompilado en el fuente de upstream o en un crate que no está declarado,
   **When** se prepara la versión, **Then** falla nombrando el archivo.

---

### User Story 3 - Licencias de todos los crates (Priority: P1)

Cada crate que entra en el paquete fuente pasa el gate de licencias con las mismas reglas que las
dependencias de Zig y los módulos de Go: texto de licencia en su árbol, licencia permitida o
excepción declarada en el manifiesto, y lista de licencias en `debian/copyright`.

**Why this priority**: el principio IV nunca se relaja; sin esto no se puede publicar.

**Independent Test**: el paquete de prueba con un crate sin licencia, o con una licencia fuera de la
lista, falla antes de compilar; con la excepción declarada, pasa.

**Acceptance Scenarios**:

1. **Given** un crate con licencia permitida, **When** corre el gate, **Then** pasa y su licencia
   aparece en la lista que imprime `lock` para `debian/copyright`.
2. **Given** un crate sin texto de licencia o con una licencia no permitida, **When** corre el gate,
   **Then** la versión falla antes de compilar, nombrando el crate.
3. **Given** un crate que incluye código C propio (un crate `-sys` con el fuente de una biblioteca),
   **When** corre el gate, **Then** las licencias de ese código también pasan por el gate.

---

### User Story 4 - Cualquiera recompila el paquete fuente (Priority: P2)

Un tercero baja el paquete fuente publicado (código de upstream, componente de crates y carpeta
`debian/`) y sigue la guía de recompilación: obtiene el toolchain declarado, lo verifica y compila
sin red, y obtiene el mismo `.deb` que el publicado.

**Why this priority**: es la garantía de transparencia del principio VII; la guía ya cubre Zig y Go
y se amplía.

**Independent Test**: la prueba automática de la guía de recompilación pasa con el paquete de
prueba en Rust.

**Acceptance Scenarios**:

1. **Given** el paquete fuente publicado de un paquete en Rust, **When** se sigue la guía, **Then**
   la compilación sin red produce un `.deb` con el mismo sha256 que el publicado.

---

### User Story 5 - Nuevas versiones sin trabajo manual (Priority: P2)

El detector de versiones propone la versión nueva de Zellij; `debfactory lock` recalcula los crates
y el toolchain si cambiaron, y el PR se construye como cualquier otro.

**Why this priority**: Zellij publica versiones cada pocas semanas; sin esto, cada una sería trabajo
manual (principio VIII).

**Independent Test**: subir la versión del paquete de prueba con un crate nuevo en `Cargo.lock` y
ejecutar `lock` actualiza el lockfile y muestra el cambio por crate; el build verifica el crate
nuevo.

**Acceptance Scenarios**:

1. **Given** una versión nueva con crates distintos, **When** se ejecuta `lock`, **Then** el lockfile
   registra el componente nuevo y el resumen lista los crates agregados, quitados y cambiados.
2. **Given** una versión nueva que exige un Rust más reciente que el declarado en el manifiesto,
   **When** se prepara, **Then** falla con un mensaje que dice qué versión de Rust pide upstream.
3. **Given** una versión nueva que cambia el commit de una dependencia git, **When** se ejecuta
   `lock`, **Then** el resumen lo muestra como un cambio de ese crate.

---

### Edge Cases

- Un crate que upstream toma de su propio árbol (`path = ...`, los 21 locales de Zellij, entre ellos
  los plugins): se toma del fuente, que ya está verificado contra el tag; no es una dependencia
  aparte.
- Varios crates salen del mismo commit de un repositorio git (Zellij no tiene; Strata tenía 24): el
  repositorio se obtiene una vez y cada crate queda verificado contra ese commit.
- Un crate que solo usa una compilación (p. ej. solo los plugins WebAssembly): entra al cierre y pasa
  por el gate igual que los demás.
- Dos versiones del mismo crate en `Cargo.lock` (frecuente en Rust): las dos entran si la
  compilación las usa, cada una con su checksum.
- Un crate con código C propio que se compila con un compilador de C (`cc`): ese código va en el
  componente y pasa el gate; las dependencias de compilación de C van en `debian/control`.
- Un crate que trae binarios precompilados (pruebas, objetos de Windows): la versión falla con el
  nombre del crate y del archivo, salvo que el manifiesto lo quite con su motivo; si la compilación
  lo necesitaba, falla sin red. Un binario que la compilación necesita y no tiene fuente (como el
  módulo WebAssembly de Rune en Strata) no se puede publicar.
- El `Cargo.lock` no está en el tarball o no corresponde al `Cargo.toml` (la compilación con el lock
  congelado lo detecta): la versión falla; la herramienta no genera un lock propio.
- La compilación intenta descargar algo (un crate faltante, el índice de crates.io, un toolchain
  distinto): la red está cortada y cargo corre en modo sin red; falla.
- Upstream pide un Rust más nuevo que el declarado (`rust-version` del `Cargo.toml` raíz): falla al
  preparar la versión, sin intentar bajar otro toolchain. Un `rust-toolchain.toml` del fuente se
  ignora: no cambia el toolchain ni hace fallar la versión (FR-002).
- El fuente trae una configuración de cargo (`.cargo/config.toml`) que cambia de dónde salen los
  crates (fuentes, registros, parches) o qué compilador o enlazador se usa: la versión falla antes
  de vendorizar, nombrando el archivo y la clave.
- Un programa en Rust sin dependencias externas no declara `deps`: no hay componente de crates, y
  la compilación sin red y el toolchain fijo siguen aplicando.
- Una Build-Depends que no existe en una suite (p. ej. una versión mínima de una biblioteca que
  Debian 12 no tiene): la suite se excluye en el manifiesto con su motivo, como en las fases 009 y
  013.

## Requirements *(mandatory)*

### Functional Requirements

**Toolchain**

- **FR-001**: Un manifiesto de nivel 2 MUST poder declarar el toolchain oficial de Rust (versión y
  URL de static.rust-lang.org por arquitectura), igual que los de Zig y Go; su sha256 por
  arquitectura MUST quedar en el lockfile y verificarse antes de usarlo, junto con la firma GPG que
  publica upstream, con la llave fijada en el paquete (como Go).
- **FR-001a**: El manifiesto MUST poder declarar componentes adicionales del toolchain (la biblioteca
  estándar de otro objetivo, como `wasm32-wasip1`), cada uno con su sha256 en el lockfile y su firma
  verificada con la misma llave.
- **FR-002**: La compilación MUST usar solo el toolchain declarado y MUST NOT poder cambiarlo por
  otro (ningún archivo de toolchain del fuente ni gestor de toolchains puede bajar otro).
- **FR-003**: Si la versión mínima de Rust que pide upstream es más nueva que la declarada, la
  preparación de la versión MUST fallar diciendo qué versión pide.

**Crates**

- **FR-004**: El gestor de dependencias `cargo` MUST obtener, en un entorno aislado y con el
  toolchain verificado, los crates que necesita la compilación sin red, y exigir que cada crate de
  crates.io dé exactamente el checksum que fija `Cargo.lock` de upstream.
- **FR-005**: Cada crate que venga de un repositorio git MUST verificarse contra el commit completo
  que fija `Cargo.lock`; su sha256 MUST quedar en el lockfile. Un repositorio git solo MAY
  descargarse desde la URL que declara `Cargo.lock`, y la URL MUST aparecer en el resumen de `lock`
  para que se revise en el PR.
- **FR-005a**: La configuración de cargo que traiga el fuente de upstream (`.cargo/config.toml` o
  `.cargo/config`) MUST NOT poder cambiar de dónde salen los crates ni qué herramientas compilan o
  enlazan. Si trae fuentes o registros alternativos, parches, rutas sustitutas, opciones de red o
  credenciales, o si cambia el compilador, su envoltorio, el enlazador, el ejecutor o las
  herramientas de compilación (también por variables de entorno o por opciones del compilador), la
  versión MUST fallar, nombrando el archivo y la clave. No hay excepciones: el resto de la
  configuración (p. ej. otras opciones del compilador o alias) se admite, porque es parte del
  fuente verificado contra el tag.
- **FR-006**: El componente MUST contener solo los crates que necesitan las compilaciones que declara
  el paquete: para Linux amd64 y arm64, y para los objetivos adicionales declarados, cada una con
  sus paquetes y features. Los crates solo de otras plataformas o solo de features desactivadas
  MUST NOT incluirse. Las compilaciones (objetivos, paquetes y features) MUST declararse en un solo
  sitio que use tanto el cierre como la compilación, para que no puedan diferir.
- **FR-007**: Los crates verificados MUST ir en un componente propio del paquete fuente, como el de
  Zig y el de Go, y su sha256 MUST quedar en el lockfile. Generarlo es una orden explícita (`lock`),
  nunca el build; cualquier diferencia posterior MUST hacer fallar la versión.
- **FR-008**: La compilación MUST usar solo los crates de ese componente, sin red, con el
  `Cargo.lock` de upstream congelado, y MUST fallar si falta alguno (falla cerrado).
- **FR-009**: El componente MUST ser reproducible: el mismo `Cargo.lock`, las mismas features y el
  mismo toolchain dan el mismo archivo, byte a byte.
- **FR-010**: Un crate del componente que contenga binarios precompilados (objetos, bibliotecas,
  ejecutables o módulos WebAssembly, para cualquier plataforma) MUST hacer fallar la versión,
  nombrando el crate y el archivo, salvo que el manifiesto lo quite del componente con su motivo.
  Lo quitado MUST NOT estar en el paquete fuente; si la compilación lo necesitaba, MUST fallar.
- **FR-010a**: Un binario precompilado en el fuente de upstream MUST hacer fallar la versión, salvo
  que el manifiesto lo declare como regenerado, con su motivo. Un archivo regenerado MUST borrarse
  antes de compilar, en la doble compilación y en la guía de recompilación, para que el binario
  publicado solo pueda llevar lo que se compiló desde el fuente. En esta fase aplica a los paquetes
  con gestor `cargo`; extenderlo a los demás gestores de nivel 2 queda para otra fase, para no
  cambiar ghostty ni lazysql (FR-016).

**Licencias**

- **FR-011**: Cada crate del componente MUST pasar el gate de licencias con las reglas de la fase 009
  (FR-027): texto de licencia en su árbol, licencia permitida o excepción (`license_exceptions` con
  el crate como dependencia), y su licencia listada en `debian/copyright`, que escribe el mantenedor
  a partir de la lista de licencias por crate que imprime `lock`, y que se revisa en el PR.

**Compilación y publicación**

- **FR-012**: Las opciones de compilación (variables de entorno de compilación, orden de las
  compilaciones, binarios a instalar) MUST vivir en la carpeta `debian/` del paquete; la herramienta MUST NOT tener
  casos especiales por paquete (principio I).
- **FR-013**: La doble compilación, el lintian del `.dsc` y de los `.deb`, la prueba de instalación,
  la compilación hospedada (fase 009) y la verificación de la PC MUST funcionar con paquetes en Rust
  igual que con los de Zig y Go.
- **FR-014**: La guía de recompilación de nivel 2 MUST cubrir el caso de Rust, y una prueba
  automática MUST seguirla con un paquete de prueba en Rust.
- **FR-015**: La procedencia publicada de cada versión MUST registrar el toolchain de Rust y el
  resultado de la verificación de los crates (de crates.io y de git), para que el sitio la muestre
  como hoy.

**Compatibilidad**

- **FR-016**: Los paquetes de nivel 1, ghostty (Zig) y lazysql (Go) MUST seguir construyéndose sin
  cambios en sus manifiestos ni en sus `.deb`.
- **FR-017**: Agregar otro programa en Rust de nivel 2 MUST NOT requerir cambios en la herramienta:
  basta su manifiesto, su lockfile y su carpeta `debian/`.

### Key Entities

- **Toolchain de Rust**: versión, URL oficial por arquitectura, sha256 en el lockfile, firma GPG y
  llave fijada; componentes adicionales por objetivo, con su sha256 y firma.
- **Crate**: nombre, versión, origen (crates.io o git con URL y commit), checksum de `Cargo.lock` o
  commit, licencias detectadas. Solo los del cierre de las compilaciones declaradas.
- **Compilación declarada**: objetivos, paquetes y features de una invocación de cargo; determinan el
  cierre de crates y la compilación.
- **Archivo quitado o regenerado**: ruta (en un crate o en el fuente de upstream) y motivo.
- **Componente de crates**: archivo del paquete fuente con todos los crates verificados; su sha256
  en el lockfile.
- **Excepción de licencia de un crate**: la misma entidad de la fase 009, con el crate como
  dependencia.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: Zellij 0.46.1 se publica en nivel 2 para amd64 y arm64 en todas las suites configuradas
  no excluidas, con las dos compilaciones idénticas en cada combinación.
- **SC-002**: El binario publicado de Zellij enlaza curl y SQLite del sistema, y lintian no encuentra
  en él copias embebidas de bibliotecas.
- **SC-003**: El paquete fuente de Zellij no contiene ningún crate solo de otras plataformas, y el
  binario no lleva ningún archivo precompilado: los plugins salen de su fuente.
- **SC-004**: El 100 % de los crates de Zellij que entran en el paquete fuente pasan el gate de
  licencias, con licencia permitida o excepción declarada.
- **SC-005**: Un tercero que sigue la guía obtiene, desde el paquete fuente publicado y sin red, un
  `.deb` con el mismo sha256 que el publicado.
- **SC-006**: Una versión nueva de Zellij se prepara con `lock` y un PR, sin cambios en la
  herramienta ni pasos manuales más allá de revisar el PR.
- **SC-007**: Los paquetes existentes (nivel 1, ghostty y lazysql) se reconstruyen con el mismo
  sha256 que el publicado tras integrar la fase.

## Assumptions

- rust-lang.org publica para cada toolchain, y para cada biblioteca estándar por objetivo, un sha256
  y una firma GPG con la llave de Rust; se usan como en el toolchain de Go.
- Basta el toolchain oficial de Rust para Linux (`rustc`, `cargo` y la biblioteca estándar); no hace
  falta rustup.
- El cierre de crates se calcula para Linux amd64 y arm64 a la vez y con las features del paquete;
  incluye las dependencias de compilación (build scripts y macros), que también se ejecutan durante
  la compilación.
- La compilación de Rust es reproducible con las opciones habituales (rutas recortadas, fecha fija,
  sin datos de la máquina); si no lo fuera en algún caso, la doble compilación lo detecta y la
  versión no se publica.
- El manifiesto de Zellij, su `debian/` y sus excepciones de licencia se hacen en `packages` después
  de integrar esta fase; aquí se usa un paquete de prueba en Rust. Si Zellij necesita algo que
  Debian 12 o Ubuntu 24.04 no tienen, esas suites se excluyen con motivo.
- Zellij compila sin la feature de curl embebido, con la misma funcionalidad: el curl del sistema da
  lo mismo. La parte de servidor web (`web_server_capability`) se mantiene, como en el binario
  oficial.
- AWS-LC, la biblioteca criptográfica que usa rustls, se compila desde el código C que trae su crate
  y queda dentro del binario: Debian no la tiene como biblioteca, así que no hay copia del sistema
  que usar. Pasa por el gate como cualquier código C de un crate.
