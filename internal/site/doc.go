// Package site es el modelo del sitio web del repositorio
// (specs/006-repo-website) y su exportación para opentepache-site
// (specs/011-site-app): reúne el estado publicado, los manifiestos y la
// configuración en site.json, que la aplicación del repositorio
// opentepache/site convierte en páginas y sube.
//
//   - model.go: el modelo (site.json, data-model.md §1) y FromData.
//   - verify.go: el modelo contra los índices Packages de la generación (FR-009).
//   - commands.go: los comandos de agregar, verificar y quitar el repositorio.
//   - export.go: la escritura atómica de <data>/site/site.json.
//
// No genera páginas ni sube nada: eso vive en opentepache/site, y la
// orquestación del paso site, en internal/ci.
package site
