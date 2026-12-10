# Research: Reconstrucción solo bajo demanda

Decisiones de diseño de la fase 012. Parten de la decisión de reconstrucción de la fase 010
(`internal/ci/rebuild.go`, `Decide`; `internal/ci/plan.go`, `PlanPR`/`decideTool`;
`internal/ci/run.go`, paso 3b de `ci main`) y la cambian lo mínimo.

## D1. Solo la etiqueta decide la comprobación completa

**Decision**: `RebuildDecision.All` pasa a ser verdadero solo con la etiqueta `rebuild-all` o con
etiquetas ilegibles. Las rutas de construcción cambiadas (`Paths`), los archivos de
configuración cambiados (`Config`) y la diferencia no calculable dejan de decidir: se conservan
como información para los avisos. Los motivos (`Reason`) quedan en `label`, `label-unreadable` y
`none`. Desaparecen `build-paths`, `config` y `diff-unavailable` como motivos.

**Rationale**: es la decisión del mantenedor (FR-002–FR-005). Conservar los campos de
información en la misma estructura deja el informe en un solo lugar (`Lines`) y el plan JSON
(`ci plan`, `ci matrix`) sigue mostrando qué cambió.

**Alternatives considered**:
- Hacer configurable la regla (una opción `ci.rebuild_on_tool_change`): sería otra perilla para un
  solo mantenedor con una sola política (constitución IX). Se rechaza.
- Quitar `Decide` y la lectura de `build-paths.txt`: se perdería el aviso de FR-009, que es lo que
  le dice al mantenedor cuándo poner la etiqueta.

## D2. Etiquetas ilegibles: falla segura

**Decision**: se conserva la falla segura de la fase 010 cuando no se pueden leer las etiquetas:
en el PR (`PRInput.LabelsUnreadable`) y en `main` (`mergedLabel`, al no poder listar commits ni
leer sus PR). Con el motivo nuevo `label-unreadable`, el informe distingue "lo pediste" de "no
pude saber si lo pediste" (FR-006).

**Rationale**: si el mantenedor puso la etiqueta, saltarse la comprobación por un fallo de la API
lo engañaría. El caso es raro y su costo, acotado (una comprobación completa como las de hoy).

**Alternatives considered**: tratar las etiquetas ilegibles como ausentes. Más rápido, pero
rompería el único mecanismo que queda para pedir la comprobación.

## D3. La diferencia de la herramienta se sigue calculando, solo para avisar

**Decision**: el PR y `main` siguen comparando `from..to` contra el `build-paths.txt` de la
versión nueva (PR: el checkout `.tool` del workflow; `main`: el clon parcial `<data>/tool.git`).
Un error deja una línea de aviso (`no se pudo comparar …`) y no fuerza nada. Si en `main` no se
puede crear o actualizar el clon, también solo avisa.

**Rationale**: FR-009 pide listar las rutas de construcción cambiadas. El costo es un `git diff`
de nombres; el clon parcial ya existe en la PC.

**Alternatives considered**: calcular la diferencia solo en el PR y en `main` imprimir solo las
versiones. Más simple, pero FR-011 pide la misma información en el log de `main`, y el código ya
está.

## D4. Detección de cambios de política de contenido (FR-010a)

**Decision**: una función nueva compara la configuración de la base (`git show <base>:…`) con la
del checkout, por claves de primer nivel de `config/debfactory.yaml` leídas como YAML genérico:

| Archivo | Claves que cuentan como política de contenido |
|---------|-----------------------------------------------|
| `config/licenses.yaml` | cualquier cambio (`allowed`, `exception_only`) |
| `config/debfactory.yaml` | `lintian`, `elf_dependencies`, `maintainer`, `completions_image`, `level2` |

El resultado (`Policy`, la lista de claves cambiadas, p. ej. `licenses`, `lintian`) agrega al
informe la recomendación explícita de `rebuild-all`. Si el archivo de la base no se puede leer o
no es YAML válido, se toma como cambio de política (aviso conservador; no reconstruye). En
`main`, la base es `last_main_sha`.

**Rationale**: son los valores compartidos que entran en un `.deb` o en un gate y que la
validación de manifiestos no revisa contra lo publicado (spec, casos límite). Comparar YAML
genérico por clave evita falsos avisos por comentarios o formato y no exige que la versión vieja
de la configuración sea válida para la herramienta nueva.

**Alternatives considered**:
- Avisar por archivo: cualquier cambio en `debfactory.yaml` (p. ej. `site.app` en packages#94)
  recomendaría reconstruir todo. El aviso perdería valor.
- Comparar con `config.Config` tipado: obliga a que la configuración vieja cargue con la
  herramienta nueva, y un campo nuevo con valor por defecto se vería como cambio.
- Incluir `suites` y `arches`: no cambian el `.deb`; una suite nueva sigue el flujo de ampliación
  (fase 007) y quitarla falla en la validación.

## D5. `ci.code_paths` conserva su papel de disparador de la validación

**Decision**: `ci.code_paths` (en packages: `config/` y `debfactory.version`) sigue decidiendo
cuándo se validan todos los manifiestos (FR-003) y qué archivos se listan en el aviso. Deja de
disparar la comparación. No cambia el esquema de la configuración; en `packages` solo cambia el
comentario de la clave.

**Rationale**: la validación es barata (segundos) y detecta un manifiesto que ya no encaja con la
configuración o con la herramienta nueva.

**Alternatives considered**: validar todos los manifiestos en cada PR. Costo despreciable, pero
cambia el comportamiento de PR que no tocan nada compartido sin necesidad.

## D6. Paso 3b de `ci main`

**Decision**: la estructura queda igual: si cambió algún `ci.code_paths` desde `last_main_sha`,
o si alguna PR integrada lleva la etiqueta, se ejecuta `checkCode`, que valida todos los
manifiestos y compara todo solo si `All`. El nivel 2 ya comparado en el PR no se recompila
(fase 010, FR-012).

**Rationale**: FR-007 y FR-011. El cambio queda en la decisión (D1) y en las líneas (D7), no en el
flujo.

## D7. Formato del informe

**Decision**: dos prefijos en lugar de uno. `reconstrucción:` dice qué se decidió y por qué (una
línea). `aviso:` dice qué cambió sin comprobarse (una línea por causa). El contrato está en
[contracts/pipeline.md](contracts/pipeline.md). Las mismas líneas van al log de `ci pr`, al
resumen del check, al resumen de `ci matrix` y al log de `ci main`.

**Rationale**: separar la decisión de los avisos hace evidente que el PR no comprobó lo publicado,
que es el riesgo que el mantenedor acepta (SC-005).

## D8. Riesgo aceptado y su mitigación

**Decision**: un cambio de herramienta o de política que altere sin querer un `.deb` ya publicado
no se detecta sin la etiqueta. Aparece:
1. cuando el paquete publique una versión o revisión nueva (la PC lo reconstruye y verifica);
2. en la siguiente comprobación completa;
3. en una restauración (`repo rebuild`), que exige el sha256 de `state.yaml` y falla nombrando el
   paquete.

La documentación (FR-014) recomienda la etiqueta para cambios del armado de `.deb`, de la
verificación de upstream, de las imágenes de prueba y de la política de contenido, y una
comprobación completa antes de depender de una restauración si hubo cambios de construcción sin
comprobar.

**Rationale**: la constitución (VII) exige que el mismo manifiesto produzca el mismo `.deb` y que
todo paquete pase sus gates antes de publicarse; las dos cosas se siguen comprobando en cada
publicación. La comprobación completa preventiva era una regla de la fase 010, no de la
constitución.

**Alternatives considered**: una comprobación completa periódica automática (p. ej. semanal). Se
deja como mejora futura si el riesgo se materializa; hoy añadiría un flujo programado más.

## D9. Despliegue

**Decision**: un solo PR en debfactory. Después, en packages, un PR que sube `debfactory.version`
y actualiza el comentario de `ci.code_paths`. El check de ese PR corre con la herramienta nueva
(el workflow la instala desde `debfactory.version` del PR), así que ya no reconstruye nada; en
`main`, la PC decide con la herramienta instalada por `just tool-install`, que debe ser la nueva
antes de integrar (mismo orden que hoy, `docs/operacion-ci.md` §3).

**Rationale**: no hay estado ni formato persistente que migrar: `RebuildDecision` solo vive en el
plan y en los informes.
