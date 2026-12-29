# Implementation Plan: Tutoriales de uso de las herramientas

**Branch**: `020-tutorials` | **Date**: 2026-12-28 | **Spec**: [spec.md](spec.md)

## Summary

Los tutoriales son archivos Markdown en el repositorio `site`, embebidos en el binario de
opentepache-site. Al generar el sitio se convierten a HTML con los estilos que ya existen y se
cruzan con `site.json` para poner la orden de instalación, las versiones y los enlaces. debfactory
no cambia: esta carpeta solo guarda el diseño.

## Technical Context

- **Lenguaje**: Go 1.26, el del sitio. **Dependencia nueva**: `github.com/yuin/goldmark` v1.8.8
  (Markdown a HTML, sin dependencias propias, MIT; es la que usa Hugo).
- **Almacenamiento**: `tutorials/<id>/{en,es}.md` en `site`. Sin base de datos ni servicios.
- **Pruebas**: `just check` en `site`; el banco de contenedores para las órdenes de los textos.
- **Límites**: 100 KB por página con CSS y script, el que ya aplica el sitio.

## Constitution Check

| Principio | Cumple | Cómo |
|---|---|---|
| III. Cadena de suministro | Sí | La dependencia queda fijada en `go.sum`. Los textos no pueden insertar HTML ni enlaces que no sean `https` |
| V. No duplicar | Sí | Los textos son propios y enlazan la documentación oficial |
| VII. Reproducible | Sí | El sitio de un estado sigue dependiendo solo de `site.json` y de la versión del binario |
| IX. Simplicidad | Sí | Sin servicios ni panel; publicar un tutorial es un PR y un release del sitio |
| X. La IA propone | Sí | Los agentes escriben y revisan sin secretos, en contenedores; el mantenedor integra |

## Decisiones

- **D1. Textos dentro del binario, no en `site.json`.** Así `site.json` no cambia de formato y
  corregir un texto no pasa por debfactory. A cambio, publicar exige un release del sitio.
- **D2. Markdown con goldmark.** Un convertidor propio sería más código que mantener. Se descartó
  escribir los textos en plantillas HTML: nadie los revisaría con gusto.
- **D3. HTML crudo rechazado al cargar**, además de omitido por goldmark: el fallo se ve en el PR y
  no como un hueco en la página.
- **D4. La orden de instalación usa la suite de OpenTepache.** El repositorio tiene prioridad baja y
  APT prefiere el paquete de la distribución: con `apt install yq`, Debian 13 instala otro programa.
  El nombre de la suite sale del archivo `.sources`, y una sola orden sirve en todas.
- **D5. Un paquete que falta avisa y no detiene la generación.** La PC genera el sitio tras cada
  publicación; un tutorial no puede bloquearla.
- **D6. Índice agrupado por la primera categoría** del primer paquete, para que cada tutorial
  aparezca una vez.
- **D7. `opentepache-site tutorials --in site.json`** lista los tutoriales probados con otra versión.

## Project Structure

En `site`:

```text
tutorials/embed.go, tutorials/<id>/{en,es}.md
internal/tutorial/{tutorial,html}.go      # lectura, comprobaciones y HTML
internal/render/tutorials.go              # páginas, índice, SEO y enlaces con los paquetes
internal/render/templates/{tutorials,tutorial}.html
```
