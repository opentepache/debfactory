# Data Model: Versiones de seguridad con espera corta

Extiende el data-model de specs/005-upstream-release-watch. Solo se listan los cambios.

## 1. Configuración (`config/debfactory.yaml` de packages)

| Campo | Tipo | Defecto | Reglas |
|---|---|---|---|
| `watch.security_cooldown` | duración (`6h`, `0h`…) | `6h` | ≥ 0 y ≤ `watch.cooldown` (FR-004); global |
| `ci.labels.security` | texto | `security` | etiqueta de los PR de seguridad; la crea `ci doctor --fix` |

## 2. Manifiesto (`watch`)

| Campo | Tipo | Reglas |
|---|---|---|
| `watch.advisory_db.ecosystem` | enum | `actions, composer, erlang, go, maven, npm, nuget, other, pip, pub, rubygems, rust, swift` |
| `watch.advisory_db.package` | texto | no vacío; nombre del paquete en la base global (p. ej. `github.com/gohugoio/hugo`) |

Opcional; si está, los dos subcampos son obligatorios. Nunca se deduce (FR-003).

## 3. Aviso (`watch.Advisory`)

| Campo | Origen (repo / base global) |
|---|---|
| `ID` | `ghsa_id` |
| `Severity` | `severity` (`low`, `medium`, `high`, `critical` o vacío) |
| `Summary` | `summary` |
| `URL` | `html_url` |
| `Withdrawn` | `withdrawn_at` no nulo |
| `Patched []string` | `vulnerabilities[].patched_versions` / `vulnerabilities[].first_patched_version` (solo las del paquete declarado), normalizadas (research D2) |

Un aviso retirado o sin versiones corregidas no cuenta. La severidad no influye (aclaración 1).

## 4. Candidata y espera (`watch`)

- `Candidate.Advisories []Advisory`: los avisos que la candidata corrige (`watch.Fixes`); vacía en
  una candidata normal. Es de seguridad si no está vacía.
- `Waiting.Security bool`: la versión en espera más alta espera la de seguridad.
- `Pick(..., wait func(version) time.Duration)` devuelve además `next time.Time`: la primera vez
  que alguna versión en espera cumplirá su espera.

Regla de seguridad (FR-001): `v` corrige el aviso A si alguna `P` de A cumple
`P > current`, `v >= P` y `v` está en la serie de `P` (research D2).

## 5. Estado del detector (`$RUNNER_TEMP/debfactory-watch/state.json`)

| Campo | Nuevo | Contenido |
|---|---|---|
| `last_cycle`, `pending`, `stopped`, `releases` | no | como en specs/005 |
| `advisories` | sí | `"repo:<upstream>"` o `"db:<ecosystem>/<package>"` → `{etag, body}` |
| `due` | sí | paquete → momento de la siguiente revisión (research D5) |

Si se pierde, el ciclo siguiente es completo y las consultas van sin ETag (como hoy).

### Ciclo de vida de `due[pkg]`

```text
sin entrada ──(ciclo ve versiones en espera)──▶ due = min(next, publicación + security_cooldown de las que esperan la normal)
due <= now ──(lanzamiento horario sin ciclo completo vencido)──▶ revisión parcial del paquete ──▶ due recalculado o borrado
cualquier revisión sin versiones en espera ──▶ entrada borrada
```

## 6. Resumen del ciclo

Decisiones nuevas o cambiadas en la tabla `| paquete | publicada | nueva | decisión |`:

| Decisión | Cuándo |
|---|---|
| `pr-abierto #N (seguridad: GHSA-…)` / `pr-actualizado #N (seguridad: …)` | candidata de seguridad |
| `en-espera (elegible …, seguridad)` | la versión en espera más alta es de seguridad |
| `… ; avisos: error (<causa>)` | la consulta de avisos falló; se aplicó la espera normal y se abrió o actualizó el issue `watch` |
| `… ; avisos: sin presupuesto` | no quedaba presupuesto; se aplicó la espera normal (no es un fallo) |

La línea final dice `ciclo completo` o `revisión parcial (N paquetes)` y suma las consultas de
avisos (`consultas de avisos A (B × 304)`).
