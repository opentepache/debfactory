# Implementation Plan: Páginas de paquete completas y órdenes con aspecto de terminal

**Branch**: `021-package-pages` | **Date**: 2026-12-29 | **Spec**: [spec.md](spec.md)

## Summary

Los textos viven en el repositorio `site`, un archivo YAML por paquete dentro del binario, como los
tutoriales. debfactory agrega a `site.json` dos datos opcionales: qué instala cada paquete, leído de
los índices de la generación, y qué versión trae cada distribución, que recoge una orden semanal
aparte. El aspecto de terminal es CSS más una marca por línea que se calcula al generar.

## Technical Context

- **Lenguaje**: Go 1.26 en los dos repositorios. **Dependencia nueva** en `site`:
  `mvdan.cc/sh/v3` (el analizador de shfmt, BSD-3), para saber dónde empieza cada orden.
- **Servicios externos**: `qa.debian.org/madison.php` y `people.canonical.com/~ubuntu-archive`, las
  consultas públicas de versiones de Debian y Ubuntu. Dos peticiones por semana, sin credenciales.
- **Pruebas**: `just check` en los dos repositorios, con servidores falsos.

## Constitution Check

| Principio | Cumple | Cómo |
|---|---|---|
| III. Cadena de suministro | Sí | Nada de lo consultado se instala ni decide una publicación. La dependencia queda en `go.sum` |
| V. No duplicar | Sí | La tabla deja claro qué trae ya la distribución |
| VII. Reproducible | Sí | El sitio depende solo de `site.json` y del binario. El `.deb` no cambia |
| VIII. Automatización | Sí | La consulta es un temporizador; un fallo queda en el journal y se ve en la fecha de la página |
| IX. Simplicidad | Sí | Una orden y un temporizador más, en la misma PC |
| X. La IA propone | Sí | Los agentes redactan y revisan sin secretos; el mantenedor integra |

## Decisiones

- **D1. Los textos en `site`, no en los manifiestos.** El manifiesto ya admite un resumen en
  español, pero editar 77 lanzaría 77 construcciones en el PR y su descripción entra en el `.deb`.
  Si un manifiesto trae textos en español, los de `site` tienen preferencia.
- **D2. Consulta aparte (`debfactory site distro`)**, que escribe `<data>/site/distro.json`; `site
  export` lo lee si existe. Se descartó consultar al exportar: una caída de red afectaría a la
  publicación.
- **D3. Madison y no los índices firmados.** Son 25 KB frente a decenas de MB por suite. El dato es
  informativo, llega por HTTPS y no decide nada; con los índices habría que mantener sus llaves.
- **D4. Una respuesta vacía o con error no reemplaza los datos** de esa distribución.
- **D5. Tabla corta de nombres** en el código: `yq` es `yq-go` en las distribuciones, donde `yq` es
  otro programa. Los demás coinciden (comprobado por página oficial en las siete suites). Un paquete
  nuevo con nombre repetido se agrega ahí.
- **D6. La versión se recorta a la de upstream**: sin época, revisión ni sufijos (`+ds`, `~us1`). Si
  no queda un número con punto, se guarda vacía y la página dice que lo incluye.
- **D7. Analizador de shell y no expresiones regulares**: hay documentos incrustados, comillas de
  varias líneas y bucles; con una regla simple aparecerían `$` donde no hay una orden.
- **D8. Los símbolos se pintan con CSS** desde un atributo, fuera del texto. El botón copia
  `textContent`, que no cambia.

## Project Structure

```text
debfactory: internal/site/{contents,distro}.go, cmd/debfactory/site.go,
            ci/host/debfactory-distro.{service,timer}
site:       catalog/{embed.go,<paquete>.yaml}, internal/catalog/catalog.go, internal/shell/shell.go,
            internal/render/{render.go,catalog.go}, templates/, assets/site.css, i18n/
```

## Orden de entrega

1. debfactory: datos nuevos (compatible con el sitio instalado, que los ignora).
2. site: textos, página y terminal (compatible con un `site.json` sin los datos).
3. En la PC: `just tool-install`, `setup.sh` (temporizador) y `just site-install`.
