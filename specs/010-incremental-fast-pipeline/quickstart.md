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

Prueba de fallo: en un entorno de prueba, alterar el `.orig` del artefacto de fuente → `accept`
falla con `verify` y el nombre del archivo.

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
de respaldo con la marca no abre otro; la siguiente ejecución que pasa `generate` lo cierra con
comentario. En producción, observar un mes de issues con la etiqueta `pipeline-failure`.
