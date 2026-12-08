# Research: Sitio web como aplicación propia

Decisiones de diseño de la fase 011. Cada una cita los requisitos de `spec.md` que resuelve.

## D1. Dónde se corta el código (FR-001, FR-003, FR-004)

**Decisión**: la frontera es el **modelo del sitio** (`site.json`, data-model §1 de la fase 006),
la misma que ya usa `debfactory site build --in site.json`.

- **Se queda en debfactory**: lo que arma y verifica el modelo, porque depende de la configuración,
  los manifiestos, el estado y la generación (`internal/site/model.go`, `verify.go`,
  `commands.go`), más la exportación nueva (D2).
- **Pasa al repositorio del sitio**: lo que convierte el modelo en páginas y las sube
  (`render.go`, `seo.go`, `i18n.go`, `embed.go`, `templates/`, `assets/`, `i18n/`, la subida por
  fases y el borrado diferido de `internal/sync/site.go`) y sus pruebas.

El render solo depende de debfactory por `manifest.ReservedNames`, para rechazar paquetes cuyo
nombre chocaría con una ruta del sitio. El repositorio del sitio tiene su propia lista, y
debfactory la sigue validando en los manifiestos. La lista forma parte del contrato
(contracts/site-data.md).

**Alternativas descartadas**:
- Mover también la construcción del modelo. La aplicación tendría que leer manifiestos,
  configuración y estado, lo que contradice la decisión del clarify (FR-004a).
- Compartir el código como módulo Go importado. El módulo de debfactory es `internal/` y no se
  puede importar; publicarlo como biblioteca ataría las versiones de los dos repositorios.

## D2. El archivo de datos del sitio (FR-004, FR-004a, FR-012)

**Decisión**: debfactory escribe `<data>/site/site.json` con el modelo actual (`schema: 1`, con el
`provenance.json` de cada versión embebido, como ya hace `FromData`).

- Lo escribe en cada publicación, retiro, refresco y acción `site`, después de verificar el
  modelo contra los índices de la generación vigente.
- La escritura es atómica: archivo temporal y `rename` en el mismo directorio.
- Se escribe con `<data>/lock` tomado, el mismo bloqueo que toman la publicación y el cambio de
  generación, así que nunca describe una generación a medio cambiar.
- El campo `schema` es la versión del contrato. Un cambio incompatible lo sube, y la aplicación
  rechaza un `schema` que no conoce (FR-004).
- No hace falta un formato nuevo: `schema: 1` ya tiene todo lo que el sitio muestra, incluida la
  procedencia.

**Alternativas descartadas**:
- Referenciar los `provenance.json` por ruta. Obligaría a la aplicación a conocer la estructura
  de `<data>/provenance/`; embebidos, son unos KB por versión.
- Un formato nuevo, por ejemplo un directorio con un archivo por paquete. No aporta nada sobre
  `schema: 1`, y obligaría a reescribir los fixtures de las pruebas de la fase 006.

## D3. Cómo detecta la aplicación un archivo atrasado (caso límite, FR-004a)

**Decisión**: la aplicación lee el serial de la generación vigente en `<data>/public/current`, un
enlace a `gen-N`, y en el `gen-N.json` correspondiente. Lo compara con `serial` de `site.json`.
Si no coinciden, termina con error sin subir nada y nombra los dos seriales. No lee los índices
de la generación: eso ya lo hizo debfactory al exportar.

## D4. Bloqueo y concurrencia (FR-008)

**Decisión**: la aplicación toma `<data>/lock` sin esperar (`flock` no bloqueante), igual que hoy
`SyncSite`. Lo mantiene mientras lee `site.json` y el serial, genera y sube.

- **Dentro del flujo**: debfactory ya soltó `<data>/lock` al terminar la sincronización y sigue
  teniendo `<data>/ci/lock`, que serializa las ejecuciones del flujo. La aplicación toma
  `<data>/lock` sin conflicto, y ninguna otra ejecución del flujo puede empezar hasta que termine.
  **Carrera con el temporizador**: entre la exportación y la ejecución, el temporizador puede
  tomar `<data>/lock`. En ese caso, la aplicación del flujo sale con el código 3, y debfactory la
  vuelve a ejecutar cada 10 segundos durante 2 minutos como máximo. Una subida del temporizador
  dura segundos, y además sube lo mismo, porque lee el mismo `site.json`. Solo si el código 3 sigue
  después de esos 2 minutos, es un fallo de la etapa (FR-009).
- **Manual o temporizador**: si una publicación tiene el bloqueo, la aplicación termina con el
  código 3 y el mensaje "hay una operación en curso". El temporizador lo vuelve a intentar en su
  siguiente disparo.

**Alternativa descartada**: pasar el descriptor de `<data>/ci/lock` al proceso hijo. Es más
complejo y no hace falta: el bloqueo que protege la generación es `<data>/lock`.

## D5. Integración con el flujo (FR-009, FR-010, FR-016)

**Decisión**: la etapa `site` de `ci main`, `ci retire`, `ci refresh` y `ci site` pasa a hacer dos
cosas:

1. Exporta `site.json` (D2).
2. Ejecuta la aplicación instalada: `<site.app> publish --data <data>`. Por defecto `site.app` es
   `/srv/debfactory/site/current/opentepache-site`, y se puede cambiar en `config/debfactory.yaml`.

Detalles de la ejecución:

- **Entorno mínimo**: solo `PATH`, `HOME`, `LANG` y `TZ`. Así la aplicación no hereda
  `GITHUB_TOKEN`, el token de la App ni `GNUPGHOME`. `HOME` le permite a rclone encontrar la
  configuración de `dfpub` (D7).
- **Resultado**:
  - salida 0: la etapa pasa y debfactory cierra el issue `site` si estaba abierto;
  - código 3: se reintenta (D4);
  - cualquier otro código, el 3 tras los reintentos, la aplicación ausente o el límite de tiempo
    vencido: debfactory abre o comenta el issue `site`, y la ejecución del flujo termina con error,
    como hoy (`failErr`).
  - En ambos casos la publicación ya terminó y no se revierte (FR-010).
- **Registro**: debfactory copia al log del flujo la salida de la aplicación, incluida su línea de
  resumen (FR-015).

**Alternativa descartada**: un servicio que vigile `site.json` (opción C del clarify). Agrega una
pieza más y hace que debfactory lea el resultado más tarde.

## D6. Instalación en la PC (FR-017, FR-018)

**Decisión**:

- **Releases**: el repositorio del sitio publica releases `vX.Y.Z` desde un workflow propio. Cada
  release lleva el binario `opentepache-site-linux-amd64` y su atestación
  (`actions/attest-build-provenance`), con las mismas reglas que `tool.yml` de debfactory: Go de
  `go.mod`, `CGO_ENABLED=0`, `-trimpath` y la versión en `-ldflags`.
- **Instalación**: en la PC se usa una receta nueva de debfactory, `just site-install [versión]`.
  Sin versión, toma el último release.
  1. Baja el binario con `gh release download`.
  2. Verifica la atestación con `gh attestation verify`, exigiendo el repositorio
     `opentepache/site` y su workflow de release.
  3. Comprueba que `opentepache-site version` dice la versión pedida.
  4. Lo instala en `/srv/debfactory/site/releases/<versión>/`.
  5. Mueve el enlace `/srv/debfactory/site/current` de forma atómica.

  Si algo falla, `current` no cambia. La versión anterior queda en disco, así que volver atrás es
  repetir la orden con esa versión.
- **La receta vive en debfactory** junto a `tool-install`, porque es operación de la PC y casi
  nunca cambia. Agregarla requiere un release de debfactory una sola vez; después, cada versión
  del sitio se instala sin tocar debfactory (FR-002).
- **Versión visible (FR-018)**: las páginas llevan
  `<meta name="generator" content="opentepache-site X.Y.Z">` y el pie muestra la versión. El
  registro de subida guarda la versión de la aplicación y el `schema` del archivo de datos.

**Alternativa descartada**: reproducir el binario en la PC, como hace `tool-install`. Ahí existe
porque los jobs de `packages` ejecutan ese binario fuera de la PC. Para el sitio basta con la
atestación: el binario solo corre en la PC y no firma nada.

## D7. Almacenamiento del sitio: sin cambios (FR-016, FR-016a, FR-016b)

**Decisión** (clarify, por costo): el sitio sigue en el bucket `debfactory-apt`, en el mismo
destino `r2` y con las mismas credenciales de rclone de `dfpub`. La aplicación usa el mismo
`remote` que hoy usa `SyncSite`. No hay bucket nuevo, Worker, rutas ni cambio de enrutamiento.
La regla de reescritura de Cloudflare sigue como está.

**Qué protege el repositorio APT**, ya que no hay aislamiento por credenciales (FR-016a):

- **Rutas del repositorio**: son las de `dists/` y `pool/`, más todas las rutas del campo `files`
  de `gen-N.json` de la generación vigente. La aplicación ya lee ese archivo para el serial (D3).
  Así, un archivo nuevo en la raíz de una generación (otro keyring, por ejemplo) queda protegido
  sin release de la aplicación. `checkPath` de la fase 006 se amplía con ese conjunto. Si no hay
  generación vigente, la aplicación no sube nada (§2 del data-model).
- **Subida**: solo sube archivos de su árbol generado, que ya pasó `checkPath`.
- **Borrado**: solo borra rutas que salen de su propio registro de subida (`previous_files` y
  `pending`, el borrado diferido de la fase 006), y antes de borrar vuelve a pasar cada ruta por
  `checkPath`. Una ruta del repositorio en el registro es un error y no se borra nada.
- **Archivos que nunca se borran** (FR-016c): `favicon.ico`, `apple-touch-icon.png` y
  `robots.txt` (constante del código; el sitio los genera y los actualiza), más la lista `keep` de
  `config.yaml`, con los archivos de verificación de buscadores subidos a mano
  (`googlef57dfebf1575ae7f.html`, `BingSiteAuth.xml`). Una ruta protegida nunca entra en la fase
  de borrado: si sale del registro, se descarta del borrado y se avisa en el log. Una ruta de
  `keep` que el sitio no genera tampoco se puede generar: si el árbol la trae, la aplicación falla
  sin subir nada.
- Usa `rclone copy --files-from` y `rclone delete --files-from` con listas explícitas, nunca
  `rclone sync` sobre la raíz del bucket, igual que hoy.
- Además: ejecución con un entorno mínimo (sin `GNUPGHOME` ni tokens de GitHub), y solo binarios
  atestados e instalados por el mantenedor (D6).

**Riesgo aceptado**: un binario comprometido de la aplicación podría escribir o borrar en el
bucket del repositorio. La atestación y la instalación manual lo acotan, y las firmas de los
índices lo hacen detectable: `apt` rechaza un `InRelease` alterado, y `debfactory repo verify`
compara el remoto con la generación. Es el mismo riesgo que hoy tiene el generador interno.

**Mejora futura** (fuera de alcance): un bucket propio con un token limitado y un Worker de
Cloudflare para servir los dos bajo el mismo dominio. Las Origin Rules que lo harían sin código
solo existen en Enterprise. El Worker es gratis hasta 100 000 peticiones diarias (unas 25 000
visitas al sitio) y después cuesta 5 USD al mes. Se retoma cuando el presupuesto lo permita.

## D8. Migración sin cortes (SC-004)

**Decisión**: como el destino y el registro de subida no cambian, la migración es un cambio de
quién genera, sin tocar el hosting.

1. **Repositorio del sitio, v1.0.0.** Lleva el código de D1 y una prueba de paridad: para el
   fixture `testdata/site/site.json`, el árbol de `opentepache-site preview` es igual al de
   `debfactory site build`, salvo la meta `generator` y el pie (SC-004).
2. **debfactory, release A.**
   - Agrega `site export` y la ejecución de `site.app` (D5).
   - Si `site.app` está vacío, usa el generador interno, así que este release no cambia nada
     hasta configurarlo.
3. **PC**: `just site-install`, y después `opentepache-site publish --dry-run`.
   - Esperado: con la misma versión de las páginas, la primera subida solo cambia las páginas
     por la meta `generator` y el pie.
   - El registro `<data>/sync/r2.site.json` sigue siendo el mismo, así que el borrado diferido
     continúa sin saltos.
4. **`packages`**: un PR que pone `site.app` en `config/debfactory.yaml`. A partir de ahí, el flujo
   usa la aplicación.
5. **debfactory, release B.**
   - Quita el generador interno (`render`, plantillas, recursos y la parte de subida del sitio de
     `internal/sync/site.go`) y las órdenes `site build`, `site serve` y `site sync`.
   - Si `site.enabled` es verdadero, `site.app` pasa a ser obligatorio.
   - `just site` y `just site-serve` se mudan al repositorio del sitio (SC-006).

## D9. Qué queda de `debfactory site` (FR-003, FR-011)

**Decisión**:

- **`debfactory site export`**: reemplaza a `site data`. Escribe `<data>/site/site.json` con
  `<data>/lock` tomado, o lo imprime con `--out -`. Sirve para regenerar el archivo a mano, por
  ejemplo tras actualizar debfactory sin publicar nada.
- **La acción `site` de `main.yml` se mantiene** como atajo (FR-011): ejecuta `ci site`, que
  exporta y llama a la aplicación, igual que el flujo.

## D10. Regeneración periódica (FR-007, historia 4)

**Decisión**: unidades systemd `opentepache-site.service` (`Type=oneshot`, usuario `dfpub`) y
`opentepache-site.timer` (cada 6 horas), en `ci/host/` de debfactory junto a las demás y
activadas por `setup.sh`.

- El servicio ejecuta `/srv/debfactory/site/current/opentepache-site publish --data
  /srv/debfactory/data`.
- Sin cambios, no sube nada (registro de subida).
- Con una publicación en curso, termina con el código 3 sin marcar error en systemd
  (`SuccessExitStatus=3`).

**Fallos del temporizador** (FR-010, constitución VIII): la aplicación no tiene token, así que no
abre issues. `debfactory ci doctor` muestra el resultado del último disparo
(`systemctl show opentepache-site.service -p Result -p ExecMainStatus`) y lo marca ❌ si no fue
`success`. Además, la siguiente ejecución del flujo ejecuta la aplicación de nuevo y, si el
problema persiste, abre el issue `site`.

**Alternativa descartada**: un temporizador que ejecute `debfactory site export` y luego la
aplicación. El archivo de datos solo cambia cuando cambia la generación, y eso ya lo exporta el
flujo; el temporizador solo repara la subida.
