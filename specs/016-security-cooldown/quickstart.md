# Quickstart: validar la espera de seguridad

## 1. En debfactory (sin red)

```bash
go test ./internal/watch/ ./internal/forge/ ./internal/config/ ./internal/manifest/
go test ./internal/ci/ -run 'Watch'
just check
```

Lo que deben cubrir las pruebas (spec § Acceptance Scenarios):

| Escenario | Resultado esperado |
|---|---|
| 0.172.3 publicada hace 7 h, aviso con `patched_versions: v0.172.3`, manifiesto en 0.172.2 | PR `hugo: 0.172.2 → 0.172.3 (seguridad)`, etiqueta `security`, tabla con el GHSA |
| lo mismo, publicada hace 3 h | `en-espera (elegible …, seguridad)`, `due` = publicación + 6 h |
| sin aviso, publicada hace 7 h | `en-espera` hasta las 48 h; `due` = publicación + 6 h (para notar un aviso tardío) |
| aviso corrige 0.172.2 y el manifiesto ya está en 0.172.2 | no cuenta |
| aviso retirado, o de la base global sin revisar | no cuenta |
| 0.172.4 y 0.173.0 publicadas hace 7 h, aviso corrige 0.172.3 | propone 0.172.4; 0.173.0 espera 48 h |
| la consulta de avisos da 500 o JSON roto | espera normal; resumen `avisos: error (…)`; el ciclo no falla |
| ciclo no vencido y ningún `due` cumplido | cero peticiones a la API |
| ciclo no vencido y `due` cumplido | revisión parcial solo de ese paquete; `last_cycle` no cambia |
| PR de seguridad que se actualiza a una versión normal | se quita la etiqueta y la marca |
| `security_cooldown: 72h` con `cooldown: 48h` | la configuración no carga |
| releases y avisos reales de hugo de diciembre de 2026 | 0.172.3 propuesta ~7 h tras publicarse, no a las 48–72 h (SC-005) |

## 2. Contra GitHub, sin escribir nada

Con un token de lectura (por ejemplo `gh auth token`) y `packages` al lado:

```bash
GH_TOKEN=$(gh auth token) bin/debfactory ci watch --dry-run --package hugo --root ../packages
```

Si hugo tiene una versión de seguridad en espera, la salida dice `(dry-run) abriría un PR` con la
marca de seguridad y los avisos, o `en-espera (elegible …, seguridad)`.

## 3. En packages

1. PR que sube `debfactory.version` y agrega `watch.security_cooldown: 6h` (con comentario) en
   `config/debfactory.yaml`, commit firmado.
2. `GH_TOKEN=$(gh auth token) just ci-doctor --fix` en debfactory para crear la etiqueta
   `security`.
3. Tras integrar, el siguiente lanzamiento horario de `watch.yml` revisa lo que espera; el resumen
   del job dice `ciclo completo` o `revisión parcial`.
