---
description: "Task list for 021-package-pages"
---

# Tasks: Páginas de paquete completas y órdenes con aspecto de terminal

`df:` es este repositorio y `site:` el del sitio.

## Phase 1: User Story 1 - Decidir si un paquete sirve (P1)

- [X] T001 [US1] Contenido del paquete desde los índices en df:`internal/site/contents.go` (FR-006, FR-009)
- [X] T002 [US1] Leer y comprobar los textos en site:`internal/catalog/catalog.go` (FR-001, FR-004)
- [X] T003 [US1] Descripción, funciones, resumen del tutorial y qué instala en site:`internal/render/templates/package.html` (FR-001, FR-005, FR-006)

## Phase 2: User Story 2 - Comparar con la distribución (P1)

- [X] T004 [US2] Orden `site distro` en df:`internal/site/distro.go` y df:`cmd/debfactory/site.go` (FR-007, FR-008)
- [X] T005 [US2] Temporizador semanal en df:`ci/host/`, `setup.sh` y df:`docs/operacion-ci.md` (FR-008)
- [X] T006 [US2] Columnas de versión en la tabla de site:`internal/render/templates/package.html` (FR-007)

## Phase 3: User Story 3 - Terminal (P2)

- [X] T007 [US3] Marcar órdenes y continuaciones en site:`internal/shell/shell.go` (FR-014)
- [X] T008 [US3] Ventanas en site:`internal/tutorial/html.go`, las plantillas y site:`internal/render/assets/site.css` (FR-013, FR-015, FR-016)

## Phase 4: User Story 4 - Relacionados (P3)

- [X] T009 [US4] Relacionados y ayuda en site:`internal/render/templates/package.html` (FR-010, FR-011)

## Phase 5: Contenido y cierre

- [X] T010 Textos de los 77 paquetes en site:`catalog/`, con redacción y revisión por agentes distintos (FR-003, SC-001)
- [X] T011 Medir texto repetido, enlaces recibidos, órdenes sin cambios y tamaño (SC-002 a SC-005)
- [X] T012 `just check` en los dos repositorios
- [ ] T013 PR en debfactory y en `site`, integrados por el mantenedor; instalar en la PC
