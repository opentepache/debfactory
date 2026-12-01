# Contrato: ampliaciones hospedadas, reconstrucción selectiva y notificaciones

Cambios sobre [specs/009 contracts/pipeline.md](../../009-hosted-hardened-builds/contracts/pipeline.md).

## Órdenes

```text
debfactory ci matrix --mode pr|main            # + ampliaciones (combinaciones nuevas) y decisión de reconstrucción
debfactory test <pkg> --suite S --arch A --published --out DIR
                                               # nuevo --published: baja el .deb publicado de repo.url,
                                               # verifica su sha256 contra repo/state.yaml y lo prueba
debfactory level2 source <pkg> --suites S1,S2 --out DIR
                                               # nuevo --suites: solo esas suites (ampliación)
debfactory level2 build …                      # + lintian del .deb (falla el job), resultado en build.json
debfactory ci main --artifacts DIR             # accept también de ampliaciones; repone lo publicado del almacén;
                                               # prueba de humo amd64 siempre; fusiona provenance.json
debfactory ci notify --stage-file F            # no abre issue si la etapa actual está en $RUNNER_TEMP/debfactory-reported
debfactory verify <pkg> <versión>              # cada .deb contra el run de su atestación (campo run por atestación)
debfactory ci doctor                           # + comprueba que exista la etiqueta ci.labels.rebuild_all
```

Salida nueva del plan (informe de la PR y log de `ci main`):

```text
reconstrucción: herramienta 3cb07c7..be2dacb, sin cambios de construcción → solo validar
reconstrucción: herramienta 3cb07c7..be2dacb, cambia internal/build/level2.go (+2) → comparar todo
reconstrucción: etiqueta rebuild-all → comparar todo
reconstrucción: no se pudo comparar 3cb07c7..be2dacb (commit no encontrado) → comparar todo
ampliar: ghostty 1.4.0-0~tepache1 + suite nueva-suite (amd64 arm64): 4 compilaciones, 2 pruebas
```

Si coinciden varias causas, se imprime una línea `reconstrucción:` por causa, en el orden de
precedencia de data-model §2 (`diff-unavailable`, `build-paths`, `config`, `label`).

## Configuración (`config/debfactory.yaml` de paquetes)

```yaml
ci:
  labels:
    ci: debfactory-pr
    pub: debfactory-main
    rebuild_all: rebuild-all     # nuevo; por defecto rebuild-all
  code_paths:                    # sin cambios; debfactory.version activa la decisión por build-paths.txt
    - config/
    - debfactory.version
```

## Workflows de `packages` (los empuja el mantenedor)

```text
pr.yml
  on.pull_request.types: [opened, synchronize, reopened, labeled]      # nuevo labeled
  plan: env PR_LABELS = toJSON(github.event.pull_request.labels.*.name) # solo por env
        .tool con fetch-depth suficiente para la versión vieja de debfactory.version
  test (matriz): entrada con published=true → debfactory test --published (sin needs de l1-build)
main.yml
  test (matriz): igual que pr.yml
  publish: sin cambios de forma; el paso de respaldo `notificar un fallo sin informe` respeta la marca
```

Permisos sin cambios: los jobs hospedados siguen sin secretos; `--published` solo lee el repositorio
APT público.

## Garantías

- Ninguna ampliación cambia un archivo publicado (auditoría `OpExtend`, sin cambios).
- Una ampliación se publica completa o no se publica (si falla una combinación nueva, ninguna).
- La procedencia de las combinaciones ya publicadas no cambia al ampliar; `debfactory verify` sigue
  pasando para ellas.
- Sin `rebuild-all` y sin cambios de construcción, ninguna PR compila paquetes publicados sin cambios.
- Un fallo informado por `ci main` produce un solo issue; un fallo posterior en otra etapa sin
  informe también se notifica; toda etapa global que abre issues los cierra al volver a pasar.
