# Quickstart: validar la reconstrucción bajo demanda

## Prerrequisitos

- debfactory con esta fase integrada, release `tool-<commit>` publicado y `just tool-install`
  hecho en la PC.
- En `packages`, una rama de trabajo; commits firmados.

## Local (debfactory)

```sh
go test ./internal/ci/ -run 'Decide|RebuildLines|PlanPR|Policy|RebuildMain'
just check
```

Esperado: pasan las pruebas de la tabla de [contracts/pipeline.md](contracts/pipeline.md)
(comportamiento) con repositorios git de fixture y servidores falsos.

## Escenarios en `packages`

| # | PR | Esperado en el check | Esperado en `main` |
|---|----|----------------------|--------------------|
| 1 | Sube `debfactory.version` al commit de esta fase (cambia rutas de construcción) | sin compilar paquetes; `reconstrucción: solo los paquetes cambiados…` y `aviso: herramienta A..B cambia …`; termina en < 5 min (SC-001) | `ci: nada que publicar`, sin `compare:`; < 5 min (SC-002) |
| 2 | Cambia un comentario o `site.*` de `config/debfactory.yaml` | sin compilar; `aviso: cambia config/debfactory.yaml …`; sin aviso de política | igual que 1 |
| 3 | Cambia `lintian.never_override_patterns` (agrega una línea inocua) | sin compilar; aviso de configuración y `aviso: cambia la política de contenido (lintian); se recomienda rebuild-all…` | igual que 1 |
| 4 | El PR 3 con la etiqueta `rebuild-all` | se vuelve a ejecutar; compara todo lo publicado; `reconstrucción: etiqueta rebuild-all → comparar todo` | compara todo el nivel 1 (SC-004) |
| 5 | Una versión nueva de un paquete + un cambio de `config/` | compila y prueba solo ese paquete (SC-003) | publica solo ese paquete |

Para cada uno: en el resumen del check, buscar las líneas `reconstrucción:` y `aviso:`; en el run
de `main`, `journalctl -u debfactory-runner@pub` o el log del job, y la ausencia de
`compare:` salvo en el 4.

Si los escenarios 2–4 no hacen falta en producción, se pueden ejecutar en un fork de `packages`
o dejar cubiertos por las pruebas locales; el 1 ocurre de todos modos al desplegar la fase.
