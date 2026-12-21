# Contrato: configuración, manifiesto y ciclos

## `config/debfactory.yaml` (packages)

```yaml
watch:
  interval: 24h
  cooldown: 48h
  security_cooldown: 6h    # espera de una versión que corrige un aviso publicado (debfactory specs/016)
  rate_reserve: 500
ci:
  labels:
    security: security     # opcional; por defecto security
```

Errores de carga (`debfactory validate`, `ci doctor`, cualquier orden que lea la config):

| Valor | Mensaje |
|---|---|
| `security_cooldown: -1h` | `watch.security_cooldown: no puede ser negativo` |
| `security_cooldown: 72h` con `cooldown: 48h` | `watch.security_cooldown (72h) no puede ser mayor que watch.cooldown (48h)` |

Sin `security_cooldown`, vale 6 h; con `cooldown` menor que 6 h, la espera de seguridad es la
normal (el defecto se recorta a `cooldown`).

## Manifiesto

```yaml
watch:
  advisory_db: {ecosystem: go, package: github.com/gohugoio/hugo}   # opcional (specs/016)
```

Errores del schema: `ecosystem` fuera del enum de `data-model.md` § 2, `package` vacío o falta
alguno de los dos.

## `ci watch`

Sin cambios en flags ni salida de error. Comportamiento nuevo al lanzarse:

| Situación | Antes | Ahora |
|---|---|---|
| ciclo completo vencido o `--force` | ciclo completo | ciclo completo (y consulta avisos de lo que espera) |
| ciclo no vencido, ningún `due` cumplido | termina sin peticiones | igual |
| ciclo no vencido, algún `due` cumplido | termina sin peticiones | revisión parcial de esos paquetes |
| `--package P` | revisa P | igual (también consulta avisos si P tiene versiones en espera) |

`ci doctor` comprueba que exista la etiqueta `ci.labels.security` y `--fix` la crea (color
`b60205`, descripción `Versión que corrige un aviso de seguridad (detector)`).
