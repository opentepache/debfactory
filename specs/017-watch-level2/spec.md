# Feature Specification: Detector de versiones para paquetes de nivel 2

**Feature Branch**: `017-watch-level2`

**Created**: 2026-12-26

**Status**: Draft

**Input**: User description: "hay que permitir agregar atuin y agregar el detector de versiones con
el nivel 2"

## Contexto

El detector (specs/005) omite los paquetes que se compilan desde el fuente: sus versiones nuevas se
suben a mano. Con dive, gitleaks, sops y k3d en nivel 2 ya son siete paquetes, y atuin sería el
octavo. Sin detector, un paquete que pasó a nivel 2 por seguridad se queda atrás sin que nadie lo
note.

atuin además no se puede preparar: su fuente trae un `vendor/` con código propio (un `axoasset`
modificado que el workspace usa por ruta), y la herramienta rechaza en Rust cualquier fuente con
`vendor/`.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Una versión nueva de un paquete de nivel 2 llega como PR (Priority: P1)

El mantenedor recibe el mismo PR que en nivel 1, con el lockfile completo (fuente, toolchain y
dependencias verificadas).

**Independent Test**: con un paquete de nivel 2 en Go y un release nuevo simulado de más de 48 h, un
ciclo abre un PR que solo cambia el manifiesto y el lockfile.

**Acceptance Scenarios**:

1. **Given** un paquete de nivel 2 con una versión estable nueva que cumplió su espera, **When**
   corre el ciclo, **Then** abre un PR con `version`, `revision: 1` y la entrada nueva del lockfile.
2. **Given** una versión que corrige un aviso de seguridad, **Then** se aplica la espera de
   seguridad (specs/016) igual que en nivel 1.
3. **Given** el PR abierto y sin cambios en `main`, **When** corre otro ciclo, **Then** no se toca.
4. **Given** `watch.auto_merge: true`, **Then** el PR de nivel 2 no activa el auto-merge.

### User Story 2 - El PR dice qué revisar en un paquete compilado (Priority: P2)

**Independent Test**: el cuerpo del PR muestra las dependencias que entran, salen y cambian, y
recuerda revisar `debian/`.

**Acceptance Scenarios**:

1. **Given** una versión con dependencias nuevas, **Then** el PR las nombra y pide revisar
   `debian/copyright`.
2. **Given** una versión con las mismas dependencias, **Then** el PR lo dice.

### User Story 3 - Si no se puede preparar, se sabe por qué (Priority: P2)

**Acceptance Scenarios**:

1. **Given** una versión que pide un toolchain más nuevo que el del manifiesto, **Then** se abre la
   notificación `watch-toolchain` con la versión pedida y la declarada, y no se repite en cada ciclo.
2. **Given** un parche de `debian/patches` que ya no aplica, o un tarball que difiere del tag,
   **Then** se abre la notificación `watch-source`.
3. **Given** una dependencia con una licencia no admitida, **Then** `watch-license`; con un hash
   distinto del que declara upstream, **Then** `watch-checksums`.
4. **Given** un fallo que puede ser pasajero (red), **Then** se reintenta en el ciclo siguiente.

### User Story 4 - Un fuente de Rust con su propio vendor/ se puede compilar (Priority: P1)

**Acceptance Scenarios**:

1. **Given** un fuente de Rust con un directorio `vendor/`, **When** se ejecuta `lock`, **Then** el
   componente con los crates verificados usa otro directorio (`cargo-vendor/`) y el `vendor/` de
   upstream queda intacto, como el resto del fuente.
2. **Given** un fuente sin `vendor/` (zellij), **Then** nada cambia: el componente sigue siendo
   `vendor` y su lockfile no cambia.

### Edge Cases

- El fuente no es un asset del release (archivo del tag, sitio propio): no se exige que esté entre
  los assets; si no se puede descargar, falla `lock` con HTTP 404 y se notifica `watch-assets`.
- Upstream vuelve a publicar el mismo tag con otro contenido mientras el PR está abierto:
  `watch-tampered`, comparando también los hashes de nivel 2.
- El fuente de Rust ya trae `cargo-vendor/`: `lock` falla con un mensaje claro.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: El detector MUST tratar los paquetes de nivel 2 con las mismas reglas de versión,
  espera, avisos de seguridad, rama y un PR por paquete que los de nivel 1.
- **FR-002**: El PR MUST cambiar solo el manifiesto y el lockfile. El detector MUST NOT tocar
  `debian/` ni `toolchain.version`.
- **FR-003**: El detector MUST NOT activar el auto-merge en nivel 2: `debian/copyright` y los
  parches los revisa una persona.
- **FR-004**: El PR MUST mostrar las dependencias que entran, salen o cambian de versión, y pedir la
  revisión de `debian/copyright` si alguna entra.
- **FR-005**: Los fallos deterministas MUST notificarse una sola vez por versión, con su etapa:
  `watch-toolchain`, `watch-source`, `watch-license`, `watch-checksums`, `watch-assets` o
  `watch-tampered`. Los que pueden ser pasajeros MUST reintentarse.
- **FR-006**: En Rust, un fuente con `vendor/` propio MUST conservarlo; los crates verificados MUST
  ir en `cargo-vendor/`. Sin `vendor/` propio, el resultado MUST ser idéntico al de antes.

- **FR-007**: Una dependencia sin archivo de licencia MUST NOT hacer fallar `lock`: MUST salir como
  aviso en su resumen y en el PR del detector (constitución IV, 1.18.0). Cambia la regla de las
  specs 009, 013 y 014. Una licencia presente pero no admitida o no reconocida sigue fallando.

## Success Criteria *(mandatory)*

- **SC-001**: `ci watch --dry-run` sobre `packages` no omite ningún paquete por su nivel.
- **SC-002**: Los lockfiles de los paquetes de nivel 2 existentes no cambian con la herramienta nueva.
- **SC-003**: atuin 18.29.0 genera su lockfile y se compila con sus crates en `cargo-vendor/`.

## Assumptions

- El workflow `watch` corre en un runner de GitHub con Docker, que es lo que `lock` necesita para
  vendorizar; ni los tokens ni el socket de Docker entran en esos contenedores.
- **Fuera de alcance**: proponer solo una subida del toolchain (p. ej. un Go con correcciones de
  seguridad y la misma versión de upstream). Hoy se hace a mano, subiendo `revision`.
