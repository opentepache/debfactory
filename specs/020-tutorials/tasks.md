---
description: "Task list for 020-tutorials"
---

# Tasks: Tutoriales de uso de las herramientas

Las rutas son del repositorio `site`.

## Phase 1: Base

- [X] T001 Leer y comprobar los tutoriales en `internal/tutorial/tutorial.go` (FR-006, FR-018)
- [X] T002 Convertir a HTML sin contenido activo en `internal/tutorial/html.go` (FR-007, FR-016)

## Phase 2: User Story 1 - Aprender a usar una herramienta (P1)

- [X] T003 [US1] Página del tutorial con instalación, versiones y fecha en `internal/render/tutorials.go` y `templates/tutorial.html` (FR-001, FR-003, FR-004)
- [X] T004 [US1] Sección de tutoriales en `templates/package.html` (FR-005)

## Phase 3: User Story 2 - Encontrar un tutorial (P2)

- [X] T005 [US2] Índice, navegación, mapa del sitio y `llms.txt` (FR-002, FR-009)

## Phase 4: User Story 3 - Leer en el propio idioma (P2)

- [X] T006 [US3] Tutoriales en un solo idioma, marcados y sin alternativas falsas (FR-008, FR-009)

## Phase 5: User Story 4 - Mantener al día (P3)

- [X] T007 [US4] Avisos por paquetes que faltan y orden `tutorials` en `cmd/opentepache-site/main.go` (FR-017, FR-019)

## Phase 6: Contenido

- [X] T008 Tanda piloto (yq, direnv, find-files): redacción y revisión por agentes distintos
- [X] T009 Resto del catálogo, con el mismo reparto (FR-010 a FR-015)
- [X] T010 `just check`, tamaño de las páginas y vista previa con el `site.json` publicado (SC-005)
- [X] T011 PR en `site`, integrado por el mantenedor, y release del sitio
