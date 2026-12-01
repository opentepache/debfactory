# Quickstart: validar la fase 010

Escenarios de punta a punta. Rutas de la herramienta en `/srv/debfactory/tools/<commit>/debfactory`.

## 1. Pruebas de la herramienta (US4, SC-006)

```sh
cd ~/Develop/debfactory
time just tool-install
```

Esperado: termina en ≤ 15 min; `just check` ≤ 4 min; el log del E2E lista todos los `TestE2E*` de
hoy; `TestE2ERepo` corre `trixie-arm64` y ninguna otra combinación arm64; aparece `tepache-tiny`
publicado e instalado; un fallo de bob dice `canario (bob):`.

## 2. Ampliación de nivel 2 (US1, SC-001, SC-002)

En `packages`, agregar una suite nueva a `config/debfactory.yaml` en una PR y luego integrarla.

Esperado en la PR: el plan dice `ampliar: ghostty … + <suite> (amd64 arm64)` y la matriz tiene 4
`l2-build` y 2 `test` de ghostty (más los de nivel 1 de esa suite, sin `l1-build`). En `main`: el job
`publish` dura < 20 min, no compila ghostty, y `repo/audit.jsonl` tiene una entrada `extend` con solo
la suite nueva. Los sha256 de las demás suites en `repo/state.yaml` no cambian.

Después de publicar: `debfactory verify ghostty <versión> --suite <suite vieja> --arch amd64` y lo
mismo con la suite nueva pasan; la página de procedencia muestra el run original para las suites
viejas y el run de la ampliación para la nueva (FR-005a).

Ampliación solo a arm64 (quitar una exclusión de arm64 de un paquete de nivel 1): el log de `accept`
muestra la prueba de humo amd64 con el `.deb` amd64 publicado, tomado del almacén (FR-003), y el
`test.json` de arm64 cubre todas las suites.

Prueba de fallo: en un entorno de prueba, alterar el `.orig` del artefacto de fuente → `accept`
falla con `verify` y el nombre del archivo; con dos suites nuevas y una prueba fallida, no se
publica ninguna (FR-003a).

## 3. Reconstrucción selectiva (US2, SC-003, SC-004)

1. PR que sube `debfactory.version` a un commit que solo cambia `docs/` → informe
   `sin cambios de construcción → solo validar`, ningún job `l2-build` ni `l1-build`; < 10 min.
2. Poner la etiqueta `rebuild-all` en esa PR → se vuelve a ejecutar y compara todo.
3. PR a un commit que cambia `internal/build/` → `comparar todo` con la lista de archivos.

## 4. Lintian del nivel 2 (US3, SC-005)

```sh
just e2e    # TestE2ELevel2 incluye un caso con error de lintian en el .deb y otro en el .dsc
```

Esperado: el `.deb` con error falla en `level2 build`; el `.dsc` con error falla en `accept`, ambos
con la etiqueta. Antes de activar: `debfactory lint` sobre los `.deb` y `.dsc` publicados de ghostty
pasa (o tiene overrides justificados en su PR).

## 5. Notificaciones (US5, SC-007)

Pruebas unitarias en `internal/ci` (fake de GitHub): un fallo de `generate` abre un issue; el paso
de respaldo con la marca de esa etapa no abre otro; con la marca de otra etapa (fallo informado y
luego corte en otra etapa) sí abre o actualiza el issue de respaldo (FR-020); la siguiente ejecución
que pasa `generate` lo cierra con comentario. En producción, observar un mes de issues con la etiqueta `pipeline-failure`.

## Referencias

- **T037 (2026-11-30), lintian sobre ghostty 1.4.0 publicado**: los 18 archivos se bajaron del
  repositorio público (`pool/main/g/ghostty/`) con su sha256 igual al de `repo/state.yaml` (el
  almacén de la PC no es legible desde la sesión del mantenedor). `debfactory lint` de la fase 010
  (con `--show-overrides`) pasa en los 8 `.deb` (trixie, forky, resolute, stonking × amd64, arm64)
  y en los 4 `.dsc`, sin errores ni overrides. Solo hay avisos: `executable-not-elf-or-script`
  (el `.desktop` de kio con bit ejecutable), `groff-message` en las páginas de manual de trixie y,
  en los `.dsc`, `no-nmu-in-changelog` y `source-nmu-has-incorrect-version-number` (el sufijo
  `+debNN` de la suite). No hace falta una revisión nueva ni overrides antes de activar el gate.
