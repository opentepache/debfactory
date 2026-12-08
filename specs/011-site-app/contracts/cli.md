# Contrato: órdenes

## `opentepache-site` (repositorio `opentepache/site`)

```text
opentepache-site publish  [--data DIR] [--dest NAME] [--dry-run] [--config FILE]
opentepache-site preview  --in site.json --out DIR
opentepache-site serve    --dir DIR [--addr 127.0.0.1:8080]
opentepache-site version
```

- **`publish`**: la orden del flujo, del temporizador y del mantenedor.
  1. Toma `<data>/lock` sin esperar.
  2. Lee `<data>/site/site.json` y el serial vigente (data-model §2), y comprueba que coinciden.
  3. Genera el árbol en `<data>/site/<digest>/` y aplica el límite por página.
  4. Sube por fases (assets, páginas y borrado diferido) al destino `--dest`; sin `--dest`, al
     `default` de `config.yaml`.
  5. Actualiza el registro de subida.

  Con `--dry-run` genera el árbol y dice qué subiría y borraría, sin escribir en el destino ni en
  el registro (FR-006).
- **`preview`**: genera el árbol desde un `site.json` cualquiera, sin `<data>`, sin bloqueo y sin
  subir nada. Es lo que usan `just site` del repositorio del sitio y las pruebas.
- **`serve`**: sirve un árbol generado, solo en loopback, como hoy `debfactory site serve`.
- **`version`**: imprime `X.Y.Z` y termina.
- **`--config`**: por defecto `/srv/debfactory/site/config.yaml` (data-model §4).

**Comprobación de `keep`**: al terminar una subida real, `publish` pide con `HEAD` cada ruta de
`keep` a `public_url`. Una respuesta distinta de 200 se avisa en stderr, pero no cambia el código
de salida. Es la única petición HTTP de la aplicación.

**Salida de `publish`**: el log de cada fase va a stderr. La última línea de stdout es una de
estas:

```text
site: serial N, P páginas, K KB la mayor; r2: subidas S, borradas B (opentepache-site X.Y.Z)
site: serial N sin cambios en r2; nada que subir (opentepache-site X.Y.Z)
site: no hay ninguna generación publicada; nada que generar
```

**Códigos de salida**:

| Código | Significado | Quién lo trata |
|---|---|---|
| 0 | subido, sin cambios, o nada publicado | — |
| 1 | fallo al generar o subir (página > 100 KB, rclone, verificación de nombres, ruta del repositorio o de `keep` en el árbol, ruta del repositorio en el registro) | debfactory abre el issue `site` |
| 2 | uso incorrecto o configuración inválida | debfactory abre el issue `site` |
| 3 | `<data>/lock` tomado: hay una operación en curso | temporizador: éxito silencioso (`SuccessExitStatus=3`); flujo: reintenta cada 10 s durante 2 min como máximo y después abre el issue `site` (research D4) |
| 4 | `site.json` atrasado o ausente (serial distinto del vigente) | debfactory abre el issue `site`; se repara con `debfactory site export` |
| 5 | `schema` no soportado | debfactory abre el issue `site`; se instala una aplicación que lo entienda |

## debfactory (cambios)

```text
debfactory site export          [--root DIR] [--data DIR] [--out FILE|-]
```

- **`site export`**: reemplaza a `site data`.
  - Arma y verifica el modelo, y lo escribe en `<data>/site/site.json` con `<data>/lock` tomado.
  - Con `--out FILE` o `--out -` lo escribe en otro sitio y no toma el bloqueo.
- **Se quitan en el release B** (research D8 paso 5): `site build`, `site serve`, `site sync` y
  `site data`.

**Etapa `site` del flujo** (`ci main`, `ci retire`, `ci refresh`, `ci site`):

1. Si `site.enabled` es falso, no hace nada (como hoy).
2. Exporta `site.json` (como `site export`).
3. Si `site.app` está vacío (solo en el release A), usa el generador interno, como hoy.
4. Si no, ejecuta `<site.app> publish --data <data>` con un entorno mínimo (`PATH`, `HOME`,
   `LANG`, `TZ`) y un límite de 15 minutos, y copia su salida al log.
5. Salida 0: la etapa pasa y se cierra el issue `site`.
6. Salida 3: se reintenta cada 10 segundos, durante 2 minutos como máximo.
7. Otra salida, el 3 tras los reintentos, la aplicación ausente o el límite vencido: se abre o
   comenta el issue `site` con la última línea de stderr, y la ejecución termina con error, como
   hoy. La publicación no se revierte.

**Configuración nueva** (`config/debfactory.yaml` de `packages`):

```yaml
site:
  enabled: true
  name: OpenTepache
  app: /srv/debfactory/site/current/opentepache-site   # nuevo; vacío = generador interno (solo release A)
```

## `just` (debfactory, en la PC)

```text
just site-install [VERSIÓN]     # baja, verifica la atestación e instala; sin versión, el último release
```

Pasos (research D6):

1. `gh release download vVERSIÓN --repo opentepache/site --pattern opentepache-site-linux-amd64`
2. `gh attestation verify <binario> --repo opentepache/site --signer-workflow
   opentepache/site/.github/workflows/release.yml`
3. Comprueba que `<binario> version` dice `VERSIÓN`.
4. `sudo install -D -m 755 -o root -g root` en `releases/VERSIÓN/`.
5. Mueve el enlace `current` de forma atómica.

Si cualquier paso falla, termina con error y `current` no cambia.
