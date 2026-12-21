# Contrato: PR de una versión de seguridad

Cambia el contrato de specs/005 (`contracts/pr-y-notificaciones.md`) solo en lo que sigue. Un PR
de una versión normal queda exactamente igual que hoy.

| Elemento | Versión normal | Versión de seguridad |
|---|---|---|
| Título | `<pkg>: <anterior> → <nueva>` | `<pkg>: <anterior> → <nueva> (seguridad)` |
| Etiqueta | ninguna del detector | `ci.labels.security` (`security`) |
| Fila "Publicada upstream" | `… (espera de 48 h cumplida)` | `… (espera de seguridad de 6 h cumplida)` |
| Sección de avisos | no | `### Avisos de seguridad` |
| Auto-merge | FR-013 a FR-015a de specs/005 | igual (FR-011) |

Cuerpo de un PR de seguridad:

```markdown
<!-- debfactory-watch pkg=hugo version=0.172.3 -->
Versión nueva de **hugo** propuesta por el detector de versiones.

|  |  |
|---|---|
| Anterior | 0.172.2 (`0.172.2-0~tepache1`) |
| Nueva | 0.172.3 → `0.172.3-0~tepache1` |
| Notas | https://github.com/gohugoio/hugo/releases/tag/v0.172.3 |
| Publicada upstream | 2026-12-14 15:02 UTC (espera de seguridad de 6 h cumplida) |
| Licencia | Apache-2.0, sin cambios |
| Cambio mayor | no |
| Auto-merge | no (desactivado en el manifiesto) |

### Avisos de seguridad

| Aviso | Severidad | Resumen |
|---|---|---|
| [GHSA-cr4m-55q6-j7x8](https://github.com/gohugoio/hugo/security/advisories/GHSA-cr4m-55q6-j7x8) | medium | Stored XSS via control characters in shortcode output used as link/image URL |

Solo cambian `version`, `revision` y el lockfile; el check `verify` construye, pasa lintian y prueba la instalación en todas las suites.
```

Los avisos van ordenados por identificador. El resumen de upstream pasa sin `|`, sin saltos de
línea y recortado a 200 caracteres. Una severidad vacía se escribe `—`.

## Actualizar un PR existente (FR-010)

| Antes | Candidata nueva | Efecto |
|---|---|---|
| normal | normal | como hoy |
| normal | seguridad | título y cuerpo nuevos; se pone la etiqueta |
| seguridad | seguridad | título y cuerpo nuevos (tabla con los avisos de la candidata nueva); la etiqueta se queda |
| seguridad | normal | título y cuerpo nuevos; se quita la etiqueta |

Si poner o quitar la etiqueta falla, el PR se abre o actualiza igual y el error va al resumen y
al issue de fallo del ciclo (`watch`).

## Resumen del ciclo

Ver `data-model.md` § 6.
