# Data model: Reconstrucción solo bajo demanda

Solo cambia una estructura en memoria y en el plan JSON. No hay estado persistente nuevo ni
migración.

## 1. Decisión de reconstrucción (`RebuildDecision`, `internal/ci/rebuild.go`)

| Campo | JSON | Tipo | Cambio | Significado |
|-------|------|------|--------|-------------|
| From | `from` | string | igual | herramienta anterior (`debfactory.version` de la base) |
| To | `to` | string | igual | herramienta nueva |
| Paths | `paths` | []string | solo informa | archivos de `build-paths.txt` cambiados entre `from` y `to` |
| Config | `config` | []string | solo informa | otros `ci.code_paths` cambiados |
| Policy | `policy` | []string | **nuevo** | claves de política de contenido cambiadas (§2) |
| Label | `label` | bool | igual | alguna PR lleva `rebuild-all` |
| LabelsUnreadable | `labels_unreadable` | bool | **nuevo** | no se pudieron leer las etiquetas |
| All | `all` | bool | **cambia** | comparar todo lo publicado: `Label || LabelsUnreadable` |
| Reason | `reason` | string | **cambia** | `label` \| `label-unreadable` \| `none` |
| Detail | `detail` | string | **cambia** | solo por qué no se pudo comparar la herramienta (aviso) |
| LabelDetail | `label_detail` | string | **nuevo** | por qué no se pudieron leer las etiquetas |

**Reglas**:
- `All` MUST ser `Label || LabelsUnreadable`. Ningún otro campo lo pone en verdadero (FR-002–FR-004).
- `Reason`: `label-unreadable` si `LabelsUnreadable`; si no, `label` si `Label`; si no, `none`.
- `LabelDetail` MUST estar lleno si y solo si `LabelsUnreadable`; `Detail` nunca lleva causas de
  etiquetas. Los dos pueden estar llenos a la vez y producen líneas distintas.
- `Paths` vacío con `From != To` y `Detail` vacío significa "sin cambios de construcción".
  `Detail` no vacío con `From != To` significa "no se pudo comparar" (aviso, no decisión).
- `Policy` está ordenada según la tabla de §2.

## 2. Política de contenido

Conjunto fijo de claves de la configuración compartida que entran en un `.deb` o en un gate y
que la validación de manifiestos no compara con lo publicado (research D4).

| Clave en `Policy` | Origen | Cambia si… |
|-------------------|--------|------------|
| `licenses` | `config/licenses.yaml` | el archivo difiere en cualquier valor (YAML genérico) |
| `lintian` | `config/debfactory.yaml` → `lintian` | el subárbol difiere |
| `elf_dependencies` | `config/debfactory.yaml` → `elf_dependencies` | el subárbol difiere |
| `maintainer` | `config/debfactory.yaml` → `maintainer` | el valor difiere |
| `completions_image` | `config/debfactory.yaml` → `completions_image` | el valor difiere |
| `level2` | `config/debfactory.yaml` → `level2` | el subárbol difiere |

- La comparación es entre la base (PR: `--base`; `main`: `last_main_sha`) y el checkout, sobre
  YAML decodificado como mapas genéricos: comentarios, orden de claves y formato no cuentan.
- Archivo ausente en un lado, ilegible o con YAML inválido en la base: la clave (o `licenses`)
  cuenta como cambiada.
- Solo se calcula si el archivo está entre los cambiados, tomados del `git diff --name-only`
  completo (PR: `base...HEAD`; `main`: `last_main_sha..HEAD`), no de la lista filtrada por
  `ci.code_paths`: la detección no depende de esa configuración.

## 3. Relaciones

- `Plan.Rebuild` (`internal/ci/plan.go`) guarda la decisión; `Plan.CodeDiff` sigue listando los
  `ci.code_paths` cambiados y decide si se validan todos los manifiestos.
- `Plan.Compare` recibe todo lo publicado solo si `Rebuild.All` (FR-005).
- `RebuildDecision.Lines()` produce las líneas del contrato
  ([contracts/pipeline.md](contracts/pipeline.md)).
