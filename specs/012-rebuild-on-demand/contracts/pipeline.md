# Contrato: decisión de reconstrucción bajo demanda

Cambios sobre [specs/010 contracts/pipeline.md](../../010-incremental-fast-pipeline/contracts/pipeline.md),
sección "reconstrucción". Las órdenes (`ci pr`, `ci matrix`, `ci main`, `ci plan`) y sus opciones
no cambian. La etiqueta sigue siendo `ci.labels.rebuild_all` (por defecto `rebuild-all`), y
ponerla vuelve a ejecutar el PR (`pr.yml`, evento `labeled`).

## Líneas del informe

Las mismas líneas van al log de `ci pr` y de `ci main`, al resumen del check del PR y al resumen
de `ci matrix` (en stderr; stdout sigue siendo `$GITHUB_OUTPUT`).

Los paquetes que se construyen y prueban los sigue nombrando la línea `plan:` (`Plan.Summary`),
que no cambia y va antes de las de abajo (FR-008).

### Decisión: exactamente una línea `reconstrucción:` cuando hay algo que decir

```text
reconstrucción: etiqueta rebuild-all → comparar todo
reconstrucción: no se pudieron leer las etiquetas (<label_detail>) → comparar todo (falla segura)
reconstrucción: solo los paquetes cambiados; lo publicado no se compara
```

La tercera se imprime solo si hay al menos un aviso (abajo). Sin avisos ni etiqueta (un PR que
solo cambia paquetes), no hay línea `reconstrucción:`, como hoy.

### Avisos: una línea `aviso:` por causa, en este orden

```text
aviso: herramienta 3cb07c7..be2dacb cambia internal/build/level2.go (+2) sin comprobar lo publicado; pon rebuild-all para comprobarlo
aviso: herramienta 3cb07c7..be2dacb, sin cambios de construcción
aviso: no se pudo comparar herramienta 3cb07c7..be2dacb (commit no encontrado); pon rebuild-all si el cambio puede alterar los paquetes
aviso: cambia config/debfactory.yaml sin comprobar lo publicado; se validaron todos los manifiestos
aviso: cambia la política de contenido (licenses, lintian); se recomienda rebuild-all: solo una construcción revela si lo publicado la sigue cumpliendo
```

- **Herramienta**: una de las tres primeras, solo si cambió `debfactory.version`.
- **Configuración**: si cambió algún `ci.code_paths` distinto de `debfactory.version`. Lista los
  archivos separados por espacio.
- **Política**: si cambió alguna clave de política de contenido (research D4). Lista las claves en
  el orden `licenses`, `lintian`, `elf_dependencies`, `maintainer`, `completions_image`, `level2`.

Con la etiqueta (o con etiquetas ilegibles), los avisos se imprimen igual pero sin la coletilla de
acción ("sin comprobar lo publicado; pon rebuild-all…", "se recomienda rebuild-all…"). Basta
el hecho: `aviso: herramienta A..B cambia internal/build/level2.go (+2)`.

### Línea de `ci pr` sobre la validación

Reemplaza a `cambian X: se validan todos los manifiestos y se compara lo publicado`:

```text
cambian config/debfactory.yaml debfactory.version: se validan todos los manifiestos
```

## Plan JSON (`plan.rebuild`)

Ver [data-model.md](../data-model.md) §1. Los campos `from`, `to`, `paths`, `config`, `label`,
`all`, `reason` y `detail` conservan nombre y tipo. Cambian los valores posibles de `reason`, el
significado de `all` y el de `detail` (solo la herramienta). Se agregan `policy`,
`labels_unreadable` y `label_detail`. Ningún consumidor fuera de debfactory lee este objeto.

## Comportamiento

| Situación | PR: construye y prueba | PR: compara lo publicado | `main` (PC) |
|-----------|------------------------|--------------------------|-------------|
| Cambia un paquete | ese paquete | no (salvo la misma versión ya publicada, como hoy) | publica ese paquete |
| Solo `debfactory.version` | nada | no | valida manifiestos; no compara |
| Solo `config/` | nada | no | valida manifiestos; no compara |
| Cualquiera + `rebuild-all` | lo cambiado | todo lo publicado | compara todo (nivel 2 ya comparado en el PR, no) |
| Etiquetas ilegibles | lo cambiado | todo lo publicado | compara todo |
| Diferencia de la herramienta no calculable | lo cambiado | no | no compara |

La ampliación a suites o arquitecturas nuevas (fase 007) y las acciones `rebuild`, `refresh`,
`retire` y `site` no cambian.
