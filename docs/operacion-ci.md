# Operación del pipeline

Cómo se instala, se opera y se recupera el pipeline de construcción y publicación
([specs/003-ci-pipeline](../specs/003-ci-pipeline/spec.md)), repartido en dos repositorios
([specs/004-split-repos](../specs/004-split-repos/spec.md)). Desde que está en marcha es el
**único escritor** del repositorio público: el mantenedor ya no publica, retira ni sincroniza
`r2` a mano. Las órdenes locales siguen sirviendo para probar con datos desechables y con
`r2test`.

## Dos repositorios

| Repositorio | Visibilidad | Contiene | En la PC |
|---|---|---|---|
| `opentepache/debfactory` | público, sin ruleset ni runners propios; su workflow `tool.yml` publica el binario | la herramienta, la imagen del runner, `ci/host`, pruebas, specs y esta guía | `~/Develop/debfactory` |
| `opentepache/packages` | público, ruleset en `main` | `packages/`, `config/`, `repo/`, `docs/usuario.md`, workflows y `debfactory.version` | `~/Develop/packages` |

El `justfile` de la herramienta trabaja sobre `../packages` (cámbialo con `DEBFACTORY_ROOT`).
Las pruebas de la herramienta usan siempre su copia congelada `testdata/project/`.

## Piezas

| Pieza | Dónde | Qué hace |
|---|---|---|
| `pr.yml` | `packages`, runner `debfactory-pr` (usuario `dfci`) | Check de cada PR: gates 1–6, sin secretos ni publicación |
| `main.yml` | `packages`, runner `debfactory-main` (usuario `dfpub`) | Push a `main`, ejecuciones manuales y refirmado |
| `debfactory.version` | `packages` | Commit de la herramienta que usan los jobs; cambia solo por PR |
| `tool.yml` y release `tool-<commit>` | `debfactory` | Binario de cada commit de `main` (amd64 y arm64, atestado) que bajan los jobs hospedados (§12) |
| `/srv/debfactory/tools/<commit>/` | PC, de root | Cada versión instalada con `just tool-install`; montado de solo lectura en los dos runners |
| lanzador `debfactory` | imagen del runner | Ejecuta la versión que fija `debfactory.version`, o falla nombrando la que falta |
| `debfactory-runner@{ci,pub}` | PC, systemd | Un contenedor nuevo por job, con configuración JIT de un solo uso |
| `trusted-gate.sh` | imagen `pub` | Rechaza en el runner confiable todo lo que no sea `main.yml` en `main` de `packages` |
| `debfactory-refresh.timer` | PC, systemd | Lanza cada semana `refresh` (vuelve a firmar `Valid-Until`) |
| `watch.yml` | `packages`, runner de GitHub | Detector de versiones: propone cada versión estable nueva como PR (§ 6) |
| `debfactory-watch.timer` | PC, systemd | Lanza `watch.yml` cada hora; el ciclo completo corre cada `watch.interval` (24 h) |
| GitHub App `opentepache-updates` | organización `opentepache` | Identidad del detector: sus PR disparan `verify` sin aprobación y su merge dispara `main.yml` |
| `/srv/debfactory/data` | PC, dueño `dfpub` | Llavero de la subllave, almacén, generaciones y la copia del pipeline (`ci/`) |
| PR de estado | rama `debfactory/state` de `packages` | `repo/state.yaml` y `repo/audit.jsonl` tras cada publicación; lo integras tú |
| paso `site` | `ci main`, `retire`, `refresh` y `site` | Exporta `site.json` de la generación vigente y ejecuta opentepache-site, que genera el sitio web y lo sube (§ 7) |
| `opentepache-site.timer` | PC, systemd | Vuelve a generar y subir el sitio cada 6 horas, sin CI (§ 7) |
| `debfactory-stats.timer` | PC, systemd | Guarda cada día los totales de descargas por paquete (§ 14) |
| `debfactory-distro.timer` | PC, systemd | Consulta cada domingo qué versiones traen Debian y Ubuntu (§ 15) |
| regla de reescritura | zona de Cloudflare `opentepache.org` | Hace que `…/` sirva `…/index.html`; sin ella la raíz del sitio da 404 (§ 7) |
| regla de redirección | zona de Cloudflare `opentepache.org` | Lleva `opentepache.org` y `www.opentepache.org` a `apt.opentepache.org`; sin ella el sitio queda duplicado (§ 7) |
| Issues `pipeline-failure` | `packages` (públicos) | Un issue por paquete, versión y etapa que falla; se cierran solos |

## 1. Instalación (una vez)

Requisitos en la PC: `sudo apt install systemd-container uidmap jq nftables git-filter-repo`
(Docker CE con `docker-ce-rootless-extras` ya está instalado).

La migración desde el repositorio único está en
[contracts/migracion.md](../specs/004-split-repos/contracts/migracion.md) (`ci/migrate/split.sh`).
Para una instalación nueva:

1. **Herramienta.** En `~/Develop/debfactory`, con el árbol limpio: `just tool-install`. Ejecuta
   todas las pruebas, compila con el commit embebido e instala en
   `/srv/debfactory/tools/<commit>/`. Imprime el commit.
2. **Repositorio `packages` en GitHub**, público, con `debfactory.version` = ese commit y
   `ci.repository: opentepache/packages` en `config/debfactory.yaml`.
3. **PAT.** En GitHub → Settings → Developer settings → Fine-grained tokens, crea uno solo para
   `opentepache/packages` con `Administration: write` (runners JIT) y `Actions: write`
   (refresh). No lo pegues en ningún chat ni archivo del repositorio.
4. **PC.**

   ```bash
   chmod 700 ~                          # setup.sh lo exige
   just runner-image                    # imprime la etiqueta, p. ej. 2.338.2-aef378b
   sudo ci/host/setup.sh --repository opentepache/packages --runner-tag 2.338.2-aef378b --token-stdin
   # pega el PAT cuando lo pida (no se muestra)
   ```

   `setup.sh` es idempotente: crea `dfci` y `dfpub`, su Docker rootless, `/srv/debfactory`
   (con `tools/`), las unidades, el temporizador, la regla de nftables y el credstore del PAT, y
   carga las imágenes del runner en el Docker de cada usuario (fijadas por ID de contenido).
5. **GitHub (Settings de `packages`).**
   - Actions → General → Fork pull request workflows from outside collaborators: **Require
     approval for all external contributors**.
   - Actions → General → Workflow permissions: **Read repository contents** y marca **Allow
     GitHub Actions to create and approve pull requests**.
   - Rules → Rulesets → New branch ruleset sobre la rama por defecto: *Require a pull request
     before merging*, *Require status checks to pass* con el check **`verify`** (fuente GitHub
     Actions), *Block force pushes*, *Restrict deletions*, **sin bypass**. Sin el check
     obligatorio, un PR integrado mientras su check está en cola llega a `main` sin probar; los
     PR de estado lo reciben de la propia ejecución de `main`.
   - Notifications (tu cuenta) → Actions: correo para ejecuciones fallidas. Cubre los jobs que
     GitHub cancela tras 24 h en cola si la PC está apagada.
6. **Comprobar.** Con un token tuyo de lectura de la administración del repositorio:

   ```bash
   GH_TOKEN=$(gh auth token) just ci-doctor          # informe
   GH_TOKEN=$(gh auth token) just ci-doctor --fix    # además crea la etiqueta pipeline-failure
   ```

7. **Datos.** Con todo en verde, mueve los datos del repositorio a `dfpub`. Si la generación
   local es anterior a la fase 003 (sin `Valid-Until`; `repo verify` lo dice), vuelve a firmarla
   antes:

   ```bash
   bin/debfactory repo rebuild --root ~/Develop/packages     # solo si repo verify pide Valid-Until
   sudo ci/host/migrate-data.sh --root ~/Develop/packages
   sudo systemctl enable --now debfactory-runner@ci debfactory-runner@pub
   ```

   Después lanza `refresh` (Actions → main → Run workflow) para que R2 sirva la generación con
   `Valid-Until`.

## 2. Operación diaria

- **Subir un paquete.** En `~/Develop/packages`, en una rama: edita `packages/<p>/<p>.yaml` (o `packages/<p>.yaml` antes de `migrate layout`); desde
  `~/Develop/debfactory`, `just lock <p>`; commit, PR. Espera el check verde, integra. La
  ejecución de `main` construye, prueba, publica, sincroniza, verifica y abre o actualiza el PR
  de estado. Los usuarios ya tienen la versión antes de que lo integres.
- **PR de un contribuyente externo.** El check espera tu aprobación ("Approve workflows to run")
  en cada push; revisa antes el diff, sobre todo `.github/`. Si cambia un manifiesto, su lockfile
  no será coherente (no tiene la herramienta): ejecuta `just lock <p>` en su rama y súbelo
  (GitHub lo permite con *Allow edits by maintainers*). Aun aprobado, su código corre como
  `dfci`, sin secretos ni red local, y el hook impide que llegue al runner confiable.
- **PR de estado.** Intégralo sin editarlo cuando quieras. Su merge no publica nada. Si lleva más
  de 7 días abierto, aparece un issue `state-pr-age`.
- **Issues de fallo.** Título `fallo: <paquete> <versión> en <etapa>`, con el motivo y el enlace
  al log. Un fallo repetido añade un comentario; la ejecución que lo resuelve lo cierra. Son
  públicos.
- **Réplica de Ubuntu atrasada.** `archive.ubuntu.com` y `security.ubuntu.com` reparten entre
  varios servidores de Canonical, y alguno puede quedarse atrás en una actualización (404 de un
  `.deb` que el índice ya anuncia). Cada `apt-get` de las imágenes y contenedores de debfactory
  se reintenta hasta tres veces y, tras el primer fallo, cambia las fuentes de Ubuntu a
  `azure.archive.ubuntu.com` (el mismo archivo firmado; apt sigue verificando `InRelease`). El
  log del job muestra `debfactory: apt falló (intento N de 3)`. Debian y `ports.ubuntu.com` solo
  reintentan.
- **Ejecuciones manuales.** En `packages`, Actions → main → Run workflow:

  | Acción | Entradas | Efecto |
  |---|---|---|
  | `rebuild` | paquete, versión | Construye y prueba desde el commit que la declaró, con la herramienta que fija hoy `main`; si está publicada compara los sha256 y no publica |
  | `retire` | paquete, versión, motivo, `last` | Retira, sincroniza, verifica y deja el retiro en la auditoría |
  | `refresh` | — | Vuelve a firmar con `Valid-Until` nuevo, sincroniza y verifica |
  | `site` | — | Solo exporta `site.json` y ejecuta opentepache-site; no firma, no sincroniza y no toca los paquetes, los índices, el estado ni la auditoría |
  | `restore-state-pr` | — | Vuelve a crear el PR de estado desde la copia del pipeline |

## 3. Actualizar la herramienta

1. En `~/Develop/debfactory`, integra los cambios en `main`, espera a que el workflow `tool`
   publique el release `tool-<commit>` (un par de minutos) y ejecuta `just tool-install`. Se
   niega si hay cambios sin commit, si alguna prueba falla o si el binario del release no es
   idéntico al que reproduce la PC (§12); si el release aún no existe, avisa. La versión
   anterior sigue instalada. `just tool-install skip-tests` instala sin correr `just check`
   ni `just e2e` (úsalo solo si ya pasaron para ese commit); la comparación con el release se
   hace igual.
2. En `~/Develop/packages`, en una rama: `echo <commit> > debfactory.version`, commit, PR.
3. El check valida todos los manifiestos con la versión nueva y no reconstruye nada. Su resumen
   empieza con el enlace a las diferencias entre las dos versiones y avisa si el cambio toca rutas
   de `build-paths.txt` (`aviso: herramienta A..B cambia internal/build/level2.go (+2) sin
   comprobar lo publicado…`). Si el cambio puede alterar los `.deb` (ver "Reconstrucción bajo
   demanda y `rebuild-all`" en §11), pon la etiqueta `rebuild-all`: el check reconstruye todo lo
   publicado y compara los sha256. Si un `.deb` publicado cambia, falla nombrando el paquete: sube
   su `revision` en el mismo PR o corrige la herramienta.
4. Integra. Hasta ese momento, `main` sigue usando la versión anterior sin fallar. El push a
   `main` vuelve a exportar `site.json` y a ejecutar opentepache-site; si no hay paquetes que
   publicar, no publica nada más. Para volver a subir el sitio sin un push (p. ej. tras un fallo
   del paso `site`), lanza la acción `site`. Un cambio de las páginas no pasa por aquí: es un
   release de opentepache-site (§ 7).
5. **Podar versiones viejas.** `ci doctor` avisa de las instaladas que `main` no fija. Antes de
   borrar una, comprueba que ningún PR abierto la fija (el aviso no lo consulta):
   `sudo rm -r /srv/debfactory/tools/<commit>`.

## 4. Recuperación

| Situación | Qué hacer |
|---|---|
| Una ejecución murió a mitad (corte, `systemctl kill`) | Relanza (un push vacío o `rebuild` de esa versión). La siguiente completa sync, verify y el PR de estado sin reconstruir (FR-029). |
| Un job falla en el lanzador (`la versión … no está instalada`) o en la etapa `tool` | `ci notify` tampoco puede correr porque usa el mismo lanzador: solo llega el correo de GitHub por la ejecución fallida. Instala la versión fijada (`git checkout <commit> && just tool-install` en `debfactory`) y relanza. |
| Issue `fallo: pipeline - en state` | El PR de estado se cerró sin integrar, se editó o `main` cambió el estado. Si fue un cierre por error: `restore-state-pr`. Si alguien editó el estado, revisa el diff antes. |
| Issue `fallo: pipeline - en expiry` | La generación servida caduca en menos de 7 días: lanza `refresh`. Si la PC estuvo apagada, el temporizador (`Persistent=true`) lo hace al encender. |
| La PC estuvo apagada más de 30 días | `apt update` dice `is expired` a los usuarios hasta que corra `refresh`. Enciende la PC y lanza `refresh`. |
| Se perdió la PC con el PR de estado abierto | Ese PR tiene el `state.yaml` que corresponde a lo que sirve R2. En la PC nueva, tras restaurar la llave (`docs/operacion-llave.md`) y `just tool-install`: en `packages`, `git checkout debfactory/state`, `debfactory repo rebuild --root . --data /srv/debfactory/data` (reconstruye los `.deb` desde git), y vuelve a `main`. |
| Un runner no arranca | `journalctl -u debfactory-runner@pub -e`. Lo habitual: el PAT caducó (`jitconfig: HTTP 401`) o la imagen no existe (`setup.sh --runner-tag`). |

## 5. Mantenimiento

- **Actualizar el runner.** Cuando `ci doctor` avise (más de 14 días por detrás; GitHub deja de
  aceptarlo a los 30): en `debfactory`, cambia `RUNNER_VERSION` y `RUNNER_SHA256` en
  `ci/runner/runner.env` con los del release de
  [actions/runner](https://github.com/actions/runner/releases), commit, `just runner-image` y
  `sudo ci/host/setup.sh --runner-tag <nueva>`. La versión que comprueba `ci doctor` va
  embebida en el binario: instala también esa versión de la herramienta.
- **Rotar el PAT.** Crea uno nuevo con los mismos permisos, `sudo ci/host/setup.sh --token-stdin`,
  y revoca el anterior en GitHub.
- **Actualizar `actions/checkout`.** Cambia el sha de commit en `pr.yml` y `main.yml` de
  `packages` en un PR revisado.
- **Renombrar `main.yml`** exige cambiar `trusted-gate.sh` y reconstruir la imagen.
- **Rotar la llave de la App.** En la App: *Generate a private key*, cambia el secreto
  `DEBFACTORY_APP_KEY` del environment `watch` y borra la llave anterior en la App.

## 6. Detector de versiones (fase 005)

Revisa una vez al día los releases de cada paquete y propone las versiones estables nuevas como
PR, que valida el check `verify` como cualquier otro (specs/005-upstream-release-watch). No firma
ni publica: corre en un runner de GitHub, sin `<data>` ni la llave. Usa el binario publicado de
la herramienta, verificado como en los demás jobs hospedados (§12). `ci watch` se niega a correr
en el runner `pub` y en cualquier runner propio que no sea el `ci` (retirado en la fase 009).

### Instalación (una vez)

1. **Crear la App.** opentepache → Settings → Developer settings → GitHub Apps → *New GitHub
   App*: nombre `opentepache-updates`, sin webhook, permisos de repositorio **Contents: Read and
   write** y **Pull requests: Read and write** (Metadata queda en lectura, obligatorio), y
   *Only on this account*. Después: *Install App* → solo `opentepache/packages`. En la página de
   la App, anota el **Client ID** y genera una **private key** (`.pem`). La llave no va al chat
   ni a ningún repositorio.
2. **Environment y auto-merge en `packages`.** Settings → Environments → *New environment*
   `watch`: *Deployment branches and tags* → *Selected branches and tags* → solo `main`; *Add
   environment secret* `DEBFACTORY_APP_CLIENT_ID` (el Client ID) y `DEBFACTORY_APP_KEY` (el
   contenido del `.pem`). Settings → General → **Allow auto-merge**. Guarda el `.pem` con el
   respaldo de la llave GPG (fuera de la PC) y bórralo de la PC.

   La llave se carga mejor desde el archivo que pegándola:
   `gh secret set DEBFACTORY_APP_KEY --env watch --repo opentepache/packages < archivo.pem`.
   Errores de `create-github-app-token` y su causa:

   | Error | Causa |
   |---|---|
   | `'client-id' ... must be set to a non-empty string` | el environment no se llama exactamente `watch` (GitHub crea vacío el que pide el workflow) o le falta el secreto |
   | `error:1E08010C:DECODER routines::unsupported` | `DEBFACTORY_APP_KEY` no es el `.pem` completo |
   | `Not Found - ... get-a-repository-installation` | la App no está instalada en `packages` (*Configure* → *Only select repositories*) |
3. **Herramienta y workflow.** `just tool-install` con la versión que trae `ci watch` y un PR en
   `packages` que fija esa versión e incluye `.github/workflows/watch.yml` y el bloque `watch:`
   de `config/debfactory.yaml` (los tres juntos: una versión anterior rechaza el bloque `watch`).
4. **Primer ciclo.** Actions → **watch** → *Run workflow* con `force`. Con todo al día, una
   línea `sin-cambios` por paquete y ningún PR.
5. **Timer.** `sudo ci/host/setup.sh` instala las unidades; actívalo cuando `watch.yml` ya esté
   en `main`: `sudo systemctl enable --now debfactory-watch.timer`.
6. **Comprobar.** `GH_TOKEN=$(gh auth token) just ci-doctor`: environment `watch` limitado a
   `main` con sus dos secretos, "Allow auto-merge" si algún paquete lo usa y el timer.
   `just ci-doctor --fix` crea la etiqueta `security` (`ci.labels.security`) de los PR de
   seguridad; la App la pone con su permiso *Pull requests: write*, sin permisos nuevos.

### Qué hace cada ciclo

- Considera solo versiones **estables**: descarta lo marcado como pre-release por upstream y lo
  que tenga en la versión `alpha`, `beta`, `rc`, `pre`, `preview`, `nightly`, `tip`, `canary`,
  `dev` o `snapshot`. `watch.prerelease_flag: ignore` en un manifiesto ignora la marca de
  upstream (si la pone por error), nunca esos marcadores.
- Espera **48 h** desde la publicación upstream (`watch.cooldown`, global) antes de proponer nada,
  salvo las versiones de seguridad (abajo).
- Propone la versión más alta: **un PR por paquete** en `debfactory/update/<pkg>`, que cambia
  solo `version`, `revision: 1` y el lockfile (y `license.spdx` si upstream cambió a otra licencia
  permitida). Si sale otra más nueva, actualiza el mismo PR; si `main` cambió, lo regenera.
- **Auto-merge** solo con `watch.auto_merge: true` en el manifiesto y nunca con un cambio de
  versión mayor (4.x → 5.0; en `0.x`, 0.46 → 0.47) ni de licencia: esos esperan a que integres tú.

### Versiones de seguridad (fase 016)

Una versión que corrige un aviso de seguridad espera **6 h** (`watch.security_cooldown`, global,
entre 0 y `watch.cooldown`) en lugar de 48 h:

- **Qué avisos cuentan.** Los publicados (no retirados) del repositorio upstream en GitHub y, si
  el manifiesto declara `watch.advisory_db: {ecosystem: go, package: github.com/gohugoio/hugo}`,
  los **revisados** de la base global de GitHub para ese paquete. El identificador no se deduce:
  sin `advisory_db` solo cuenta el repositorio upstream. Cualquier severidad cuenta; las notas
  del release no.
- **Regla de serie.** Si un aviso dice que la corregida es 0.172.3 y `main` tiene una anterior,
  la 0.172.3 y los parches posteriores de la misma serie (0.172.4…) usan la espera corta; 0.173.0
  espera las 48 h.
- **Cuándo se consulta.** Solo si hay alguna versión en espera (con ETag, como los releases) y
  sin bajar de `watch.rate_reserve`. Si la consulta falla, se aplica la espera normal (nunca se
  acorta por un error), la decisión lo anota (`avisos: error (…)`) y se abre el issue `watch`;
  sin presupuesto solo se anota (`avisos: sin presupuesto`).
- **Revisión al cumplir la espera.** El detector guarda cuándo revisar cada paquete con
  versiones en espera (al cumplir la espera de seguridad de una versión de seguridad, y a las 6 h
  de publicarse una normal, por si aparece el aviso después). El timer horario revisa solo esos
  paquetes aunque `watch.interval` no haya vencido (`revisión parcial (N paquetes)` en el
  resumen); no cuenta como ciclo completo.
- **El PR lo dice.** Título `<pkg>: a → b (seguridad)`, etiqueta `security`, fila *Publicada
  upstream* con "espera de seguridad de 6 h cumplida" y una tabla `### Avisos de seguridad`
  (GHSA enlazado, severidad, resumen). Si el PR deja de ser de seguridad (otra candidata), se
  quitan la etiqueta y la marca. Las comprobaciones y el auto-merge son los de siempre.

Ejecutar un ciclo a mano: Actions → **watch** → *Run workflow* (`package` para uno solo; `force`
para no esperar a `watch.interval`). Probarlo en local sin escribir nada:
`GH_TOKEN=$(gh auth token) bin/debfactory ci watch --dry-run --root ../packages`.

### Decisiones del resumen

| Decisión | Qué significa |
|---|---|
| `sin-cambios` | Upstream no tiene ninguna versión estable más nueva |
| `en-espera (elegible …)` | Hay una nueva, pero aún no cumple las 48 h |
| `en-espera (elegible …, seguridad)` | La nueva corrige un aviso, pero aún no cumple las 6 h |
| `pr-abierto #n`, `pr-actualizado #n` | PR nuevo o actualizado (con `(auto-merge)` si se integrará solo) |
| `… (seguridad: GHSA-…)` | El PR propone una versión de seguridad y los avisos que corrige |
| `…; avisos: error (…)`, `…; avisos: sin presupuesto` | No se pudieron consultar los avisos: se aplicó la espera normal |
| `pr-al-día #n` | El PR ya propone la candidata sobre el `main` actual: nada que hacer |
| `pr-cerrado #n` | La versión propuesta dejó de ser candidata (retirada upstream, o `main` ya la tiene) |
| `comentado #n` | Hay una versión más nueva, pero la rama tiene commits tuyos: no la toca |
| `notificado <etapa> #n`, `ya-notificado #n` | Problema notificado (abajo); no se reintenta mientras el issue siga abierto |
| `omitido` | `watch.enabled: false` en el manifiesto |
| `pendiente-límite` | El ciclo se detuvo para no gastar las peticiones de la API; va primero en el siguiente |

La línea final dice si fue `ciclo completo`, `revisión parcial (N paquetes)` o `paquete <pkg>`,
y las consultas de releases y de avisos (`consultas de avisos A (B × 304)`).

### Notificaciones

| Issue | Qué pasó | Qué hacer |
|---|---|---|
| `fallo: <pkg> <v> en watch-license` | La versión nueva tiene una licencia fuera de la allowlist, no identificable, o no se encuentra el texto | Revisa la licencia upstream. Si el paquete sigue siendo empaquetable, corrige el manifiesto (`license`) en un PR: el ciclo siguiente vuelve a intentarlo. Si no, deja el issue abierto o cierra el paquete. |
| `… en watch-assets` | El release no tiene los assets que espera el manifiesto (cambió el nombre o el formato) | Ajusta `artifact.url`/`arch_map` en un PR; el ciclo siguiente propone la versión y cierra el issue. |
| `… en watch-checksums` | Los artefactos no coinciden con los checksums que publica upstream | No integres nada; revisa el release upstream. Se cierra solo cuando aparece una versión que sí cuadra. |
| `… en watch-tampered` | Upstream resubió un asset con la misma etiqueta (otros sha256) | Posible manipulación: el PR no se toca. Investiga antes de nada; ciérralo a mano cuando decidas (cerrar el PR del detector hace que proponga desde cero). |
| `… en watch-toolchain` | Nivel 2: la versión pide un Go o un Rust más nuevo que el del manifiesto | Sube `toolchain.version` en un PR; el ciclo siguiente propone la versión. |
| `… en watch-source` | Nivel 2: no se puede preparar el fuente (un parche no aplica, el tarball difiere del tag, un binario precompilado nuevo, `go.sum` incompleto) | Corrige el parche o el manifiesto en un PR; el ciclo siguiente vuelve a intentarlo. |
| `fallo: pipeline - en watch-ratelimit` | Tres ciclos seguidos detenidos por el límite de la API | Sube `watch.rate_reserve` solo si sobra margen, o espera: se cierra solo con un ciclo completo. |
| `fallo: pipeline - en watch` | El propio ciclo falló (API, git, descarga cortada, consulta de avisos, etiqueta `security`) | Mira el log de la ejecución; el ciclo siguiente reintenta. |

Para que el detector proponga una versión desde cero, cierra su PR (y borra la rama
`debfactory/update/<pkg>` si tiene commits tuyos).

## 7. Sitio web (fases 006 y 011)

`https://apt.opentepache.org/` es la portada del repositorio: qué es, los comandos para agregarlo
en Debian y Ubuntu, el fingerprint de la llave, la lista de paquetes y una página por paquete
(versión, fecha, licencia, suites, versiones anteriores). Inglés en la raíz y español en `/es/`.
Sin JavaScript ni recursos de terceros. Nunca se edita a mano.

Desde la fase 011 lo genera y lo sube **opentepache-site**, una aplicación del repositorio
[opentepache/site](https://github.com/opentepache/site) con sus propios releases
(specs/011-site-app). debfactory solo exporta sus datos: `<data>/site/site.json`, con lo
publicado, los manifiestos y la configuración. La aplicación sube con rclone al mismo bucket y con
las mismas credenciales que el repositorio APT. Nunca genera, sube ni borra `dists/`, `pool/`,
los archivos de la generación ni `debfactory.gpg`.

### Instalación (una vez)

1. **Regla de reescritura en Cloudflare.** R2 no sirve `index.html` en las rutas que terminan en
   `/`. En la zona `opentepache.org`: *Rules → Transform Rules → URL Rewrite → Create rule*:
   - *Custom filter expression*:
     `(http.host in {"apt.opentepache.org" "apt-test.opentepache.org"} and ends_with(http.request.uri.path, "/"))`
   - *Path → Rewrite to → Dynamic*: `concat(http.request.uri.path, "index.html")`
   - *Query*: *Preserve*.

   La regla no toca las rutas del repositorio APT (`dists/…`, `pool/…`, `debfactory.gpg`), que
   no terminan en `/`.

   **Regla de redirección.** El sitio y el repositorio viven solo en `apt.opentepache.org`:
   `opentepache.org` y `www` redirigen ahí. Sin la regla, los buscadores ven dos copias del sitio y
   las descargas por el otro nombre no se cuentan (§ 14). En la misma zona, *Rules → Redirect Rules*:
   - *Custom filter expression*:
     `(lower(http.host) in {"opentepache.org" "www.opentepache.org"})`
   - *Dynamic*: `concat("https://apt.opentepache.org", http.request.uri.path)`
   - *Status code*: 301, con *Preserve query string*.

   Los dos nombres necesitan un registro DNS con el proxy de Cloudflare activado; sin él, la regla
   no se ejecuta. Comprobación: `curl -sI https://opentepache.org/sitemap.xml` da 301 a la misma
   ruta en `apt.opentepache.org`. APT sigue la redirección, así que un equipo configurado con
   `opentepache.org` funciona igual. En los buscadores se envía solo
   `https://apt.opentepache.org/sitemap.xml`.
2. **Instalar la aplicación.** Con `gh` 2.49 o posterior (necesita `gh attestation`):
   `just site-install` (el último release) o `just site-install X.Y.Z`. Baja el binario, comprueba
   su atestación contra `release.yml` de opentepache/site y su versión, lo deja como root en
   `/srv/debfactory/site/releases/X.Y.Z/` y mueve el enlace `current`.
3. **Configurar.** `sudo ci/host/setup.sh` crea `/srv/debfactory/site/config.yaml` (de `dfpub`,
   modo 600: tu usuario no lo puede leer, `sudo -u dfpub cat …`) e instala y activa
   `opentepache-site.timer` si la aplicación ya está instalada. Revisa `remote` y `public_url`
   con `sudo -u dfpub -e /srv/debfactory/site/config.yaml`; deben coincidir con
   `repo.destinations` de `packages`. El host necesita `rclone`.
4. **Activar** en `packages/config/debfactory.yaml` (`site.app` es obligatorio con
   `site.enabled`):

   ```yaml
   site:
     enabled: true
     name: OpenTepache
     app: /srv/debfactory/site/current/opentepache-site
   ```

   Opcionalmente, `i18n.es` en los manifiestos para el resumen y la descripción en español.
   Desde la fase 015, `site.derivatives` nombra en el sitio las derivadas que usan los paquetes de
   una suite soportada; no se compilan ni se prueban aparte:

   ```yaml
     derivatives:
       - {name: "Linux Mint", version: "22", suite: noble}
       - {name: "LMDE", version: "7", suite: trixie}
   ```
5. **Comprobar.** Lanza la acción `site`, y después `GH_TOKEN=$(gh auth token) just ci-doctor`
   muestra ✅ en el sitio web, sus archivos protegidos, la versión del sitio, la aplicación
   instalada y el último disparo del temporizador.

### Operación

- **En cada `main`, `retire`, `refresh` y `site`**, el paso `site` exporta `site.json` de la
  generación vigente y ejecuta `opentepache-site publish`. El log termina con su línea:
  `site: serial N, P páginas, K KB la mayor; r2: subidas S, borradas B (opentepache-site X.Y.Z)`,
  o `site: serial N sin cambios en r2; nada que subir (…)`. Las páginas se ven al día en 1–2
  minutos (`Cache-Control` mutable de 60 s).
- **Catálogo y categorías** (fase 015). `/packages/` lista todos los paquetes con un buscador y
  `/packages/category/<id>/` cada categoría. Cada manifiesto declara una o más en `categories`,
  de la lista cerrada `manifest.Categories` (el schema la valida). Agregar o quitar una categoría
  cambia los dos repositorios: primero un release de opentepache-site con su nombre en `en` y
  `es`, después debfactory (lista y schema), al final los manifiestos. Una categoría que la
  aplicación no conoce se muestra con su identificador y deja un aviso en el log.
- **Cambiar solo la página** es un release de opentepache-site (`vX.Y.Z` en ese repositorio) y
  `just site-install X.Y.Z`; no hace falta release de debfactory ni PR en `packages`. El siguiente
  disparo del temporizador, o la acción `site`, sube el sitio nuevo.
- **Regenerar a mano en la PC**, sin CI:

  ```sh
  sudo -u dfpub env RCLONE_CONFIG=/srv/debfactory/rclone/rclone.conf \
    /srv/debfactory/site/current/opentepache-site publish [--dry-run]
  ```

  Usa el último `site.json` exportado. Si una publicación está en curso termina con el código 3
  sin tocar nada; con el código 4, `site.json` no describe la generación vigente: lanza la acción
  `site`, que lo exporta de nuevo.
- **El temporizador** `opentepache-site.timer` repite lo mismo cada 6 horas (`journalctl -u
  opentepache-site.service`). Repara un sitio atrasado; un fallo no abre issue, solo se ve en
  `just ci-doctor` y en el journal.
- **Volver a un release anterior:** `just site-install X.Y.Z` con la versión anterior (las
  instaladas quedan en `releases/`), o
  `sudo ln -sfn releases/X.Y.Z /srv/debfactory/site/current.tmp && sudo mv -T
  /srv/debfactory/site/current.tmp /srv/debfactory/site/current`.
- **Archivos que nunca se borran:** `favicon.ico`, `apple-touch-icon.png` y `robots.txt`, y los de
  la lista `keep` de `config.yaml` (hoy, las verificaciones de Google y Bing), que se suben a mano
  y la aplicación nunca genera. Tras cada subida, la aplicación avisa si alguno de `keep` no
  responde 200.
- **Un paquete que se retira del todo** desaparece del sitio; sus páginas se borran una
  sincronización después (borrado diferido, como el repositorio).

### Notificaciones

| Issue | Qué pasó | Qué hacer |
|---|---|---|
| `fallo: pipeline - en site` | No se pudo exportar `site.json` o `opentepache-site` falló: el estado no coincide con la generación, una página supera 100 KB, rclone falló, la aplicación no está instalada o no está montada en el runner | Los paquetes ya están publicados y cada página en línea sigue completa. El issue trae la última línea de error de la aplicación. Mira el log; la siguiente ejecución de `main.yml` (o la acción `site`) vuelve a intentarlo y cierra el issue. |

## 8. Agregar una suite (fase 007)

Desde la constitución v1.8.0 las suites son configuración: agregar una versión de Debian o de
Ubuntu (o renombrarla) es un PR en `packages`, sin cambiar la herramienta
(specs/007-configurable-suites).

1. **Requisitos** (constitución, alcance): Debian, Ubuntu o una derivada con `.deb`, e imagen de
   contenedor oficial para amd64 y arm64 (`docker manifest inspect debian:forky`).
2. **El PR**: una entrada en `suites` de `config/debfactory.yaml`, en el orden en que debe
   aparecer en los informes y en el sitio:

   ```yaml
   forky: {image: "debian:forky", level2_suffix: deb14, distro: debian, label: "Debian 14 (testing)", version: "14"}
   ```

   `distro` es `debian` o `ubuntu`; `label` es el nombre legible y `version` la versión corta que
   muestra el sitio; `catchall: true` solo en la suite que recibe cualquier versión de su
   distribución que no coincida con otra (hoy, sid). Actualiza la tabla de suites de
   `docs/usuario.md` en el mismo PR. `verify` construye y prueba todo también en la suite nueva.
3. **Al integrarlo**, `main.yml` amplía solo la versión actual de cada paquete a la suite nueva,
   con los mismos `.deb` y después de probarlos allí (log `plan: … ampliar N (… → forky)` y una
   entrada `extend` por paquete en la auditoría). Las versiones anteriores no llegan a la suite
   nueva; volver atrás allí es posible con las que se publiquen desde ese momento.
4. **Si la prueba falla en la suite nueva** (p. ej. testing roto por algo ajeno al paquete), ese
   paquete queda pendiente y notificado; cada ejecución de `main` lo reintenta y el issue se cierra
   solo al lograrlo. Si el fallo es del paquete en esa suite, excluye la suite en su manifiesto con
   su motivo (`exclude.suites`), por PR. Para reintentar un paquete a mano:
   Actions → **main** → `rebuild` con su paquete y versión.
5. **Cuando una testing pasa a estable** (forky → Debian 14), cambia solo su `label`; el codename
   no cambia. La testing siguiente se agrega igual.
6. **Retirar una suite** exige anunciarlo antes en `docs/usuario.md` (constitución); el
   procedimiento llega en otra fase.

## 9. Paquetes de nivel 2 (fase 008)

Un paquete de nivel 2 se compila desde el código fuente, uno por cada suite y arquitectura
(constitución II; specs/008-source-builds). El nivel 1 es el predeterminado; el nivel 2 lo elige el
mantenedor cuando compilar aporta algo que el binario oficial no da, con su `justification` en el
manifiesto. Por ejemplo: upstream no publica binarios para Linux, el programa enlaza con librerías
del sistema que cambian entre suites (`libssl3` en bookworm, `libssl3t64` en trixie y noble), o el
binario oficial incluye telemetría que el código fuente no trae.

1. **El PR** en `packages`: `packages/<p>/<p>.yaml` con `level: 2`, `justification`, `source` (el
   tarball del release o del tag en GitHub) y, en `packages/<p>/debian/`, una carpeta `debian/`
   estándar (`control`, `rules` ejecutable, `copyright`, `source/format` = `3.0 (quilt)`), **sin
   `changelog`**: lo genera la herramienta por suite. En esta fase, un solo paquete binario con el
   mismo nombre que el fuente y `Architecture: any`. `debfactory lock <p>` registra el sha256 del
   tarball (`source_sha256`). Excluye con su motivo las suites donde no compila.
2. **La versión** lleva el sufijo de la suite: `<upstream>-0~tepache<N>+<level2_suffix>`
   (`1.2.3-0~tepache1+deb12`, `+deb13`, `+u2404`…), para que nunca haya dos archivos distintos con
   el mismo nombre en el pool.
3. **Cómo se compila**: por suite, `dpkg-source -b` genera una sola vez el paquete fuente (el
   `.orig` es el tarball de upstream byte a byte), en `debfactory-source/<suite>:<arch>`, que solo
   lleva `dpkg-dev` y `xz-utils`; en CI, hasta cuatro suites a la vez. Por suite y arquitectura, un contenedor nuevo de
   `debfactory-build/<suite>:<arch>` instala las `Build-Depends` desde los repos oficiales de la
   imagen, **se desconecta de la red** y compila con `dpkg-buildpackage` como usuario sin
   privilegios en `/build/reproducible-path`, en un tmpfs. No monta `<data>` ni credenciales
   (research D1′: sbuild y piuparts no corren dentro de Docker rootless sin abrir seccomp). Cada
   combinación se compila **dos veces** con distinto entorno; si los `.deb` difieren, falla la etapa
   `compare` y no se publica. Después: lintian (sobre el `.dsc` y cada `.deb`), la prueba de
   instalación en la suite del binario y la de ciclo de vida (se instalan antes las dependencias
   del `.deb`; luego instalar, quitar, purgar y sin archivos nuevos: así se mide solo el paquete,
   porque APT nunca quita paquetes protegidos como `systemd-sysv`). Si falla en una suite no
   excluida, no se publica en ninguna. lintian del `.dsc` corre a la vez que las compilaciones y,
   si falla, las cancela; nada llega a `dist/` sin haberlo pasado.
4. **RAM**: `level2.jobs` compilaciones a la vez (3), cada una con `level2.tmpfs` (6g); un
   manifiesto puede pedir más con `build.tmpfs`, hasta `level2.tmpfs_max` (12g). `ci doctor`
   comprueba que `jobs × tmpfs` no pase de 18 GB de los 31 GB de la PC. Con
   `level2.parallel_variants: true` las dos compilaciones de cada combinación van a la vez (doble de
   memoria: ghostty usa ~12 GB por compilación); por defecto van una tras otra.
   `level2.timeout` limita cada compilación (90m) y `lintian.timeout` cada lintian (30m; falla
   cerrado).
   Las dependencias del lenguaje verificadas se guardan en la caché: las de Zig en
   `<caché>/zigdeps/<hash>` (un build reutiliza una copia solo si su árbol da exactamente el sha256
   del lockfile; `lock` siempre las baja) y los módulos de Go en `<caché>/gomod`, la caché de
   módulos de `go mod vendor`, que se vuelve a verificar contra `go.sum` en cada uso. Los crates
   de Rust van en `<caché>/cargo` (el `CARGO_HOME` de `cargo vendor`); cada `.crate` y cada clon de
   git se vuelve a verificar contra `Cargo.lock` en cada uso.
5. **arm64** va por qemu: compilar `tepache-hello` (un C mínimo) tarda unos minutos, sobre todo por
   instalar las dependencias emuladas. Un paquete grande puede tardar mucho más; un runner arm64
   nativo exigiría enmendar el principio IX.
6. **Qué se publica**: por suite, el `.dsc`, el `.debian.tar.xz` y los `.deb`, con el `.orig`
   común; los `.buildinfo` van junto a su `.deb` en el pool. El estado pasa a `schema: 2` (las
   versiones de nivel 1 no cambian) y la auditoría registra `orig` y `builds`. `repo verify`
   comprueba también el índice `Sources` y los `.buildinfo`.
7. **Suite nueva**: al agregarla (§8) o dejar de excluirla, `main` recompila el paquete en todas
   sus suites; las ya publicadas deben dar los mismos archivos y solo la nueva se publica
   (`extend` con su compilación).
8. **Fallos típicos**:
   - `build`: falta una `Build-Depends` en una suite (exclúyela con su motivo) o `rules` intenta
     descargar algo (no hay red durante la compilación).
   - `compare`: el paquete no es reproducible (fechas, rutas, orden); se arregla en `debian/` con
     un parche de quilt, nunca relajando la comparación.
   - `lifecycle`: los scripts del paquete dejan archivos tras purgar.
9. **Recompilar a mano**: `docs/recompilar-nivel2.md` del repositorio de paquetes (la prueba
   `TestE2ELevel2` la sigue tal cual en cada suite y arquitectura).

## 10. Compilación hospedada y cadena de suministro (fase 009)

**Modelo** (constitución 1.11.1 y 1.12.0; specs/009-hosted-hardened-builds):

- **GitHub compila y prueba.** En los runners estándar gratuitos (`ubuntu-24.04`,
  `ubuntu-24.04-arm`): `plan` (`debfactory ci matrix`), `l1-build`, `l2-source`, `l2-build` (las
  dos variantes en jobs distintos) y `test`. Ningún job hospedado recibe secretos ni escritura
  del repositorio; solo `id-token` y `attestations` para atestar cada archivo
  (`actions/attest-build-provenance`). Las plantillas están en `ci/workflows/`; `just ci-lint`
  las revisa.
- **La PC verifica, firma y publica.** El job `publish` (runner `debfactory-main`) descarga los
  artefactos con `debfactory ci artifacts --artifacts DIR` y ejecuta
  `debfactory ci main --artifacts DIR` (`accept`, research D17). La descarga va de 4 en 4;
  `actions/download-artifact` empieza todas a la vez y con 172 artefactos fallaba. Las descargas y
  las consultas de atestaciones se reintentan (4 intentos) y, si se agota el límite de peticiones
  del repositorio (1000 por hora para `GITHUB_TOKEN`), esperan a que se renueve: el log lo dice con
  «límite de peticiones de la API alcanzado». `accept` comprueba:
  - atestación de cada archivo, del repositorio, del workflow y del commit exactos;
  - nivel 2: las dos variantes tienen que ser idénticas;
  - nivel 1: la PC reconstruye y exige el mismo sha256;
  - lintian local;
  - prueba de humo amd64;
  - los informes de prueba de cada suite y arquitectura.

  Solo entonces firma y publica. Si `packages` no es público, el modo hospedado se niega
  (FR-012).
- **Las PR corren enteras en GitHub** (`pr.yml`), sin runners propios. Los jobs `review`
  (solo `contents: read`) y `comment` dejan un comentario de aviso con el cambio del fuente y
  Scorecard; no bloquean.
- **Modo local** (respaldo si GitHub no está disponible): `debfactory ci main --local` hace todo
  en la PC como en la fase 008.
- **Ampliaciones** (suite o arquitectura nueva en una versión ya publicada): desde la fase 010
  también corren en la matriz hospedada, solo con sus combinaciones nuevas (sección 11).

**Paquetes de nivel 2 con toolchain** (ghostty):

- El manifiesto declara `toolchain` (Zig oficial con sha256 y firma minisign fijados) y `deps`
  (`exclude_paths`, `skip` para dependencias que el build no usa, con motivo).
- `lock` verifica:
  - la firma del fuente;
  - el tarball contra el tag de git (los archivos extra, en `source.extra_files`);
  - el toolchain de cada arquitectura;
  - cada dependencia de Zig (bajada una por una con `zig fetch` en un contenedor, con el hash
    que declara upstream) y su licencia (`license_exceptions`,
    constitución IV). Una dependencia sin archivo de licencia solo da un aviso (1.18.0).
- Las dependencias viajan en el paquete fuente como `.orig-zigdeps.tar.xz`.
- El detector propone las versiones nuevas igual que en nivel 1 (specs/017), con el lockfile ya
  generado, pero **nunca** con auto-merge: el PR lista las dependencias que entran, salen y
  cambian, y hay que revisar `debian/copyright` y los parches antes de integrar. No sube
  `toolchain.version` ni toca `debian/`.
- Subir solo el toolchain (p. ej. un Go con correcciones de seguridad) sigue siendo manual:
  `toolchain.version`, `revision` + 1 y `lock`.

**Paquetes de nivel 2 en Go** (specs/013; p. ej. lazysql sin su telemetría):

- El manifiesto declara `level: 2` con `justification`, `toolchain` y `deps.manager: go` (sin
  `skip` ni `exclude_paths`):

  ```yaml
  toolchain:
    name: go
    version: 1.27.5
    url: https://dl.google.com/go/go{{version}}.linux-{{arch}}.tar.gz
    arch_map: {amd64: amd64, arm64: arm64}
    signing:
      gpg:
        fingerprint: EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796
        key_file: google-linux-signing-key.asc
        file: https://dl.google.com/go/go{{version}}.linux-{{arch}}.tar.gz.asc
  deps:
    manager: go
  ```

  La llave pública de Google (`https://dl.google.com/linux/linux_signing_key.pub`) se guarda en
  `packages/<p>/google-linux-signing-key.asc`; la subllave que firma los tarballs de Go cuelga de
  ese fingerprint. La llave viaja en el paquete fuente (`debian/upstream/toolchain-key.asc`) para
  que la guía de recompilación verifique sin bajarla de otro sitio.
- `lock` corre `go mod vendor` en un contenedor contra `proxy.golang.org` y vuelve a verificar
  cada módulo contra el `go.sum` de upstream (h1: del zip). Falla si `go.sum` cambia (upstream no
  lo tiene completo), si el fuente ya trae `vendor/` o si no hay módulos externos (quita `deps`).
  El lockfile registra cada módulo (versión, URL del proxy, h1, sha256) y `vendor_sha256`; los
  módulos viajan como `.orig-vendor.tar.xz`. `lock` imprime las licencias de los módulos
  agrupadas por SPDX: con ellas se escribe el apartado `Files: vendor/*` de `debian/copyright`
  (los textos se buscan en `vendor/<módulo>`; las excepciones se declaran por ruta de módulo).
- La línea `go` del `go.mod` no puede pedir más que `toolchain.version`: si upstream sube de
  Go, `lock` falla y dice que subas `toolchain.version`.
- `debian/rules` (plantilla en specs/013, contracts §2): `GOTOOLCHAIN=local`,
  `GOFLAGS=-mod=vendor -trimpath -buildvcs=false`, `GOPROXY=off`, `CGO_ENABLED=0` y `GOCACHE`
  dentro del árbol; `override_dh_dwz:` vacío (dwz no entiende los binarios de Go) y
  `override_dh_auto_test:` si las pruebas usan red. El binario se deja en `_build/` (`dh_prep`
  borra `debian/tmp/`). Lintian marca `statically-linked-binary` (Go enlaza estático y no hay
  `Built-Using: golang-*` que lo exima): va en `debian/<p>.lintian-overrides` con su motivo. Lo que cambie el comportamiento del binario
  (p. ej. apagar la telemetría) va en `-ldflags '-X …'` o en un parche de `debian/patches`, con
  su motivo en el manifiesto.
- La imagen de lintian lleva un parche en `debian/copyright/dep5`, que se colgaba con un XML
  "billion laughs" (libxml2 `test/recurse`). Hay un borrador del bug para Debian en specs/009.
  Lintian tiene además un límite de tiempo (`lintian.timeout`, 30m).

**Paquetes de nivel 2 en Rust** (specs/014; p. ej. Zellij con las bibliotecas del sistema y sus
plugins compilados del fuente):

- El manifiesto declara `toolchain.name: rust` (instalador oficial de static.rust-lang.org) y
  `deps.manager: cargo`. El ejemplo completo está en specs/014, contracts/level2-rust.md §1:

  ```yaml
  toolchain:
    name: rust
    version: 1.99.1
    url: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz
    arch_map: {amd64: x86_64, arm64: aarch64}
    signing:
      gpg:
        fingerprint: 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE
        key_file: rust-key.asc
        file: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz.asc
    components:   # biblioteca estándar de otro objetivo, si una compilación lo usa
      - url: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz
        signature: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz.asc
  deps:
    manager: cargo
    builds:
      - {name: main, packages: [prog], default_features: false, features: [a]}
  ```

  La llave de Rust (`https://static.rust-lang.org/rust-key.gpg.ascii`) se guarda en
  `packages/<p>/rust-key.asc` y viaja en el paquete fuente como la de Go. Cada componente se
  verifica con la misma llave y su sha256 queda en `toolchain_components` del lockfile. El
  instalador no se ejecuta: debfactory copia los directorios `rustc`, `cargo` y
  `rust-std-<triple>` (y los de cada componente) en el toolchain, y `debian/upstream/toolchain`
  lo anuncia con `layout: rust-installer` para la guía de recompilación.
- `deps.builds` declara las compilaciones (objetivos, paquetes del workspace, features). Cada una
  da una variable `CARGO_BUILD_<NOMBRE>` en `debian/upstream/cargo.mk`, que `debian/rules`
  incluye. Sin `builds` hay una compilación implícita `main` con lo que cargo compila por defecto.
  Las features se revisan en el PR: lo que cambie el comportamiento (apagar un actualizador, una
  biblioteca no libre) va aquí o en un parche, con su motivo.
- `lock` corre `cargo vendor --locked` en un contenedor y verifica cada crate:
  - los de crates.io, contra el checksum de `Cargo.lock` (el `.crate` completo y cada archivo
    vendorizado);
  - los de git, clonando el commit fijado (`git fetch --depth 1`, con sus submódulos) y comparando archivo por
    archivo; su `sha256` es el del árbol.

  Si el fuente ya trae su propio `vendor/` (atuin), se queda como está y los crates verificados
  van en `cargo-vendor/` (`vendor_dir` en el lockfile, `.orig-cargo-vendor.tar.xz`; specs/017).

  Falla si falta `Cargo.lock`, si hay un origen que no es
  crates.io ni git, o si el fuente trae `.cargo/config(.toml)` con claves que cambian los
  orígenes, la red o el compilador y el enlazador (`source`, `patch`, `net`, `include`, `build.rustc*`,
  `target.*.linker`, `env` de `CC`/`RUSTC`/`CARGO*`, `rustflags` con `linker=`, …): sin
  excepciones. Si la clave no hace falta (p. ej. un enlazador para Windows), un parche de
  `debian/patches` la quita: `lock` aplica los parches de `series` (con `git apply`, sin fuzz)
  antes de revisar y vendorizar, con cualquier gestor, igual que `dpkg-source` al compilar, y
  dice cuáles aplicó. Los crates que ninguna compilación usa (otras
  plataformas, features apagadas) quedan como stubs: su `Cargo.toml` (sin `[[bin]]`, `[[example]]`,
  `[[test]]` ni `[[bench]]`), un `src/lib.rs` vacío y el checksum; `lock` imprime cuántos. El lockfile registra cada crate (`sha256:<checksum>` o
  `git:<commit>`) y `vendor_sha256`; los crates viajan como `.orig-vendor.tar.xz`.
- `rust-version` del `Cargo.toml` (o de `[workspace.package]`) no puede pedir más que
  `toolchain.version`; `rust-toolchain.toml` se ignora: manda el manifiesto.
- **Binarios precompilados.** Un crate del cierre con un binario (ELF, PE, Mach-O, `ar`, wasm o
  esas extensiones) hace fallar `lock`; si no lo usa la compilación, se quita con
  `deps.remove: [{path, reason}]` (ruta dentro de `vendor/`). Un binario del fuente de upstream se
  declara en `regenerated: [{path, reason}]`: la compilación lo borra después de `dpkg-source -x`
  y `debian/rules` lo MUST regenerar desde el fuente.
- **Bibliotecas del sistema.** Los crates `-sys` que pueden enlazar una biblioteca del sistema
  (curl, sqlite, zlib…) se configuran para usarla (features, variables como
  `LIBSQLITE3_SYS_USE_PKG_CONFIG=1`) y la biblioteca va en `Build-Depends`, como hace Zellij con
  libcurl y libsqlite3 (specs/014, contracts §2).
- **Licencias.** El texto se busca en el directorio de cada crate. Un crate de git sin texto
  propio toma el de la raíz de su repositorio en el mismo commit (`lock` lo marca como "raíz del
  repositorio"); un crate con `build.rs` y código C suma las licencias de sus subdirectorios.
  `lock` imprime las licencias de los crates agrupadas por SPDX para `debian/copyright`.
- `debian/rules` (plantilla en specs/014, contracts §2): `include debian/upstream/cargo.mk`,
  `cargo build --frozen --offline --release --config debian/upstream/cargo-config.toml
  $(CARGO_BUILD_<NOMBRE>)`, `CARGO_HOME` dentro del árbol y
  `RUSTFLAGS=--remap-path-prefix=$(CURDIR)=/build` y `override_dh_clean:` con
  `dh_clean -Xvendor/` (dh_clean borra los `*.orig` y cada crate trae un `Cargo.toml.orig` que su
  checksum exige); ni `cargo` ni `rustc` en `Build-Depends`
  (vienen del toolchain). La compilación corre con `CARGO_NET_OFFLINE=true` y sin red.

**Firmas y procedencia de upstream:**

- Si upstream firma sus versiones, el manifiesto MUST fijar la llave (`signing`: minisign, GPG o
  sigstore); una firma con otra llave hace fallar `lock` y el build. Con sigstore y
  certificados de GitHub Actions se exige además el repositorio y el tag de upstream.
- Si upstream publica atestaciones SLSA en GitHub, se verifican. El lockfile registra
  `provenance: verified`, y un build no puede perderla.
- Cada build deja `dist/*.supply.json`.

**Exclusión de arquitecturas:**

- `exclude.arches: {arm64: motivo}` publica solo las demás.
- Quitar la exclusión amplía la versión vigente (`MissingArches`, auditoría `extend` con
  `arches`).
- El sitio muestra el motivo.

**Transparencia:**

- Cada publicación genera `provenance.json` en `<data>/provenance/<p>/<versión>.json`. Su sha256
  va en la entrada de auditoría.
- El sitio publica el archivo y una página de procedencia por versión
  (`/packages/<p>/<versión>/`).
- Cualquiera puede comprobar un paquete con `debfactory verify <p> <versión>`, sin credenciales.
- `ci doctor` comprueba que `main` exige commits firmados y que `debfactory` es público.
- Commits firmados (T052). GitHub bloquea toda PR con algún commit sin firmar, aunque se integre
  con squash, así que todos los commits de las PR de `packages` van firmados:
  - **Los del pipeline** (rama de estado y ramas del detector de versiones): los crea GitHub con
    la API GraphQL `createCommitOnBranch` y los firma él. El commit se arma en una rama auxiliar
    `debfactory-build/<rama>` que se borra al terminar; si queda una (ejecución interrumpida), la
    siguiente la borra.
  - **Los del mantenedor**: con su llave GPG registrada en GitHub y `commit.gpgsign` activado en
    el clon de `packages`:

    ```sh
    git -C ~/Develop/packages config user.signingkey CD96B8FF78839633
    git -C ~/Develop/packages config commit.gpgsign true
    ```

  - Con eso, se activa "Require signed commits" en el ruleset "package" y `ci doctor` queda en
    verde.

**Retiro del runner `ci`:**

- Al copiar los workflows nuevos a `packages` (T034), ejecuta `sudo ci/host/setup.sh --remove ci`
  (T050): el `pr.yml` nuevo ya no usa el runner `ci`. No lo retires antes de copiar el `pr.yml`
  nuevo, porque el viejo lo necesita y las PR se quedarían esperando el check `verify`. Borra el servicio, el usuario `dfci`, su Docker
  rootless, `/srv/debfactory/ci` y la regla de nftables.
- `ci doctor` deja de exigirlo y avisa mientras siga instalado.
- `watch.yml` también usaba el runner `ci` y no se movió en la fase 009: desde el retiro, sus
  ejecuciones se quedaban en cola sin runner. Ahora corre en un runner de GitHub (§6).

**Acciones del mantenedor:**

- T034: copiar `ci/workflows/*.yml` a `packages/.github/workflows/` y probar con una PR.
- T049:
  - `just tool-install`;
  - actualizar `config/licenses.yaml` y las firmas de buf y aqua;
  - `migrate layout`;
  - agregar ghostty.
- T050: retirar el runner `ci`, junto con T034.
- T052: firmar los commits propios en `packages` y activar "Require signed commits" en el
  ruleset "package".

## 11. Pipeline incremental (fase 010)

specs/010-incremental-fast-pipeline.

### Ampliaciones hospedadas

Una ampliación es una suite o una arquitectura nueva en una versión ya publicada: una suite
agregada a `config/debfactory.yaml` o una exclusión quitada de un manifiesto. Desde esta fase
corre en GitHub como una versión nueva, pero solo con sus combinaciones nuevas:
(suites nuevas × arquitecturas del paquete) ∪ (suites publicadas × arquitecturas nuevas).

**Qué corre dónde:**

| | Nivel 2 | Nivel 1 |
|---|---|---|
| GitHub | `l2-source --suites` (solo las suites que se compilan), dos `l2-build` y un `test` por combinación nueva | una arquitectura nueva: `l1-build` y sus `test`; una suite nueva de una arquitectura ya publicada: `test --published`, que baja el `.deb` publicado de `repo.url` y comprueba su sha256 contra `repo/state.yaml` |
| PC (`accept`) | atestaciones, doble compilación y lintian de las combinaciones nuevas; el `.orig` y sus componentes iguales al lockfile y a lo publicado; el `.dsc` de una suite publicada que se recompila, igual al publicado | reconstruye cada `.deb` (también los ya publicados, en minutos) y exige el sha256 publicado |

En los dos niveles la PC:

- repone desde su almacén (`<data>/store`) los archivos ya publicados, comprobados contra el
  estado, y su `build.json`/`test.json` desde la procedencia anterior (marcados `restored`). En
  nivel 1, el `test.json` de cada arquitectura une los resultados repuestos con los informes de
  GitHub de las suites nuevas;
- hace siempre la prueba de humo amd64: con el `.deb` amd64 nuevo o, en una ampliación solo a
  arm64, con el amd64 publicado del almacén (constitución IX);
- publica todo o nada: si falla una combinación nueva, no se publica ninguna.

La línea del plan dice qué corre en GitHub, por ejemplo
`ampliar: ghostty 1.4.0-0~tepache1 + suite forky (amd64 arm64): 4 compilaciones, 2 pruebas`.
La auditoría lleva una entrada `extend` con solo lo agregado.

**Procedencia de una versión ampliada:**

- `provenance.json` conserva lo de la publicación original (atestaciones, pruebas, `run`,
  `audit_seq`) y agrega las combinaciones nuevas con el run de la ampliación (`run` en cada
  atestación y prueba, `extend_seqs` con las entradas `extend`).
- `debfactory verify` comprueba cada `.deb` contra su propio run. La página de procedencia muestra
  el commit del run de cada fila.
- Una versión publicada antes de la 009 no tiene procedencia anterior: sus combinaciones viejas
  quedan sin run y se verifican sin atestación, como en el modo local.

**Reintentar una ampliación fallida:** no hace falta nada. El plan se recalcula desde el estado
en cada ejecución de `main`, y la ampliación vuelve a entrar completa hasta publicarse. El issue
se cierra solo. Si el fallo es del paquete en esa suite o arquitectura, exclúyela en su manifiesto
con su motivo. Si el paquete fuente regenerado ya no es idéntico al publicado (la herramienta
cambió cómo se genera), la ampliación falla con el archivo que difiere: publica una revisión nueva.

El flujo local (`ci main --local`) sigue disponible como respaldo y amplía como antes,
recompilando todo en la PC.

### Reconstrucción bajo demanda y `rebuild-all`

Un PR solo construye y prueba los paquetes cuyo manifiesto, lockfile o carpeta cambia
([specs/012](../specs/012-rebuild-on-demand/spec.md)). Un cambio de `debfactory.version` o de
`config/` (`ci.code_paths`) valida todos los manifiestos, pero no reconstruye ni compara lo
publicado; lo dice en avisos para que decidas si pones la etiqueta.

El informe (log, resumen del check y de `ci matrix`, log de `main`) tiene una línea
`reconstrucción:` con la decisión y una `aviso:` por cada cosa que cambió sin comprobarse:

```text
reconstrucción: solo los paquetes cambiados; lo publicado no se compara
aviso: herramienta 3cb07c7..be2dacb cambia internal/build/level2.go (+2) sin comprobar lo publicado; pon rebuild-all para comprobarlo
aviso: cambia config/debfactory.yaml sin comprobar lo publicado; se validaron todos los manifiestos
aviso: cambia la política de contenido (lintian); se recomienda rebuild-all: solo una construcción revela si lo publicado la sigue cumpliendo
```

- **Rutas de construcción:** la PR compara las dos versiones de la herramienta contra el
  `build-paths.txt` de la nueva (en la raíz de `debfactory`, una ruta o prefijo por línea; `#`
  comenta) y lista la primera ruta que cambió; la lista completa está en el plan JSON
  (`plan.rebuild.paths`). Si no se puede calcular (commit inexistente, historia reescrita), solo
  avisa.
- **Política de contenido:** si cambia `config/licenses.yaml` o alguna de las claves `lintian`,
  `elf_dependencies`, `maintainer`, `completions_image` o `level2` de `config/debfactory.yaml`
  (comparadas como YAML, no como texto), el aviso recomienda la etiqueta. La validación de
  manifiestos detecta un manifiesto que ya no encaja con la configuración, pero no si lo
  publicado sigue cumpliendo una política nueva (por ejemplo, una licencia quitada de la lista).

**Cuándo poner `rebuild-all`:** cuando el cambio puede alterar los `.deb` o sus gates: el armado
del `.deb` (`internal/build`, `internal/pkg`, `internal/assemble`, nivel 2), la descarga o la
verificación de upstream, las imágenes de compilación o de prueba, y la política de contenido.
Para documentación, el sitio, el CI o la CLI no hace falta.

**Qué se arriesga sin ella:** si un cambio altera sin querer un `.deb` ya publicado, no se nota
hasta que ese paquete publique una versión o revisión nueva (la PC lo reconstruye y verifica), la
siguiente comprobación completa o una restauración con `repo rebuild`, que exige el sha256 de
`state.yaml` y falla nombrando el paquete. Antes de depender de una restauración, si hubo cambios
de construcción sin comprobar, haz una PR con la etiqueta.

**`rebuild-all`:** la etiqueta de PR (`ci.labels.rebuild_all`, por defecto `rebuild-all`) es la
única forma de reconstruir y comparar todo lo publicado. Ponerla vuelve a ejecutar la PR. Solo la
puede poner quien tiene permiso de triage o escritura; `ci doctor` comprueba que exista
(`ci doctor --fix` la crea). Si las etiquetas no se pueden leer, se compara todo (falla segura) y
el informe dice `reconstrucción: no se pudieron leer las etiquetas (…) → comparar todo (falla
segura)`.

**Cómo agregar una ruta a `build-paths.txt`:** si un cambio de la herramienta puede alterar un
`.deb` y su ruta no está en la lista (un paquete nuevo de `internal/` que usa la construcción, por
ejemplo), agrégala en el mismo PR de `debfactory`: la lista ya no decide nada, pero alimenta el
aviso que te dice cuándo poner la etiqueta.

**En `main`:** el paso 3b de `ci main` toma la misma decisión por su cuenta: valida los
manifiestos si cambió `ci.code_paths` o la política, y compara todo solo si alguna PR integrada
desde el último `main` publicado lleva la etiqueta (`GET /repos/{repo}/commits/{sha}/pulls`).
Para los avisos usa un clon parcial de la herramienta en `<data>/tool.git`, que crea la primera
vez y actualiza con `fetch`. El nivel 2 sigue sin recompilarse en la PC en modo hospedado: ya lo
compara el job `compare` de la PR.

**En los workflows de `packages`:** `pr.yml` declara `types: [opened, synchronize, reopened,
labeled]` y pasa `PR_LABELS` y `DEBFACTORY_TOOL_DIR` como `env` del workflow, nunca interpolados
en un `run:` (`just ci-lint` lo exige). El checkout `.tool` usa `fetch-depth: 0`.

### Notificaciones

- **Sin duplicados:** `ci main` deja en `$RUNNER_TEMP/debfactory-reported` la etapa de cada fallo
  que notificó y `done` al terminar su informe. El paso de respaldo de `main.yml`
  (`notificar un fallo sin informe`, `ci notify --stage-file`) no abre otro issue si la marca
  tiene `done` o la etapa en curso. Solo abre el suyo si la ejecución murió (corte, timeout) en
  una etapa sin informar.
- **Se cierran solos:** una ejecución de `main` sin errores cierra los issues de todas las etapas
  globales (`state`, `audit`, `plan`, `validate`, `compare`, `inputs`, `generate`, `sign`, `swap`,
  `lock-repo`, `verify-repo`, `sync` y el de respaldo `pipeline`), con un comentario que enlaza la
  ejecución. `generate`, `sign`, `swap` y `lock-repo` se cierran ya al publicar (también con `ci rebuild`,
  `ci retire` y `ci refresh`, que firman una generación nueva), `verify-repo`
  al verificar el destino y `validate` al validar, aunque otro paquete falle en la misma
  ejecución. `expiry`, `state-pr-age` y `site` se cierran cuando su propia comprobación pasa.
- Los issues viejos que hayan quedado abiertos de antes de esta fase se cierran con la primera
  ejecución verde; si alguno no tiene el marcador de debfactory, ciérralo a mano.

### Lintian del nivel 2

- **GitHub:** cada job `level2 build` pasa lintian sobre su `.deb`. Un error hace fallar el job y
  no deja `build.json`; si pasa, `build.json` lleva `lintian: {result: pass, overrides: […]}`. El
  `.dsc` se sigue revisando en el job `level2 source`.
- **PC (`accept`):** exige `lintian.result == pass` en las dos variantes, pasa lintian al `.dsc` de
  cada suite que llega en el artefacto de fuente y repite el de los `.deb`, como antes.
- **Overrides prohibidos:** lintian corre con `--show-overrides`. Si una etiqueta de seguridad,
  licencia o copyright (`lintian.never_override_patterns`) aparece silenciada, en un `.deb` o en un
  paquete fuente, falla igual: el override se ignora (constitución VII). En nivel 1 la validación
  del manifiesto ya los rechaza; en nivel 2 los overrides viven en `debian/`.
- **Antes de activarlo** (T037), corre `debfactory lint` sobre los `.deb` y `.dsc` publicados de
  cada versión de nivel 2 (hoy ghostty 1.4.0, desde el almacén de la PC). Corrige cada error en
  `packages/<p>/debian/` con una revisión nueva o justifícalo con un override por PR (nunca de
  seguridad, licencia o copyright). Desde que se sube la herramienta con este cambio, el gate
  bloquea todo, sin periodo de solo aviso.

### Pruebas de la herramienta

`just tool-install` (`just check` y `just e2e`) tiene un objetivo de 15 minutos o menos. Antes
tardaba unos 38:

- `just check` ya no compila ni prueba los paquetes de `testdata/project`: queda formato, vet,
  pruebas unitarias y de integración, ci-lint y `validate` (4 minutos o menos).
- `just e2e` compila al arrancar su propio proyecto: la configuración y la documentación de
  `testdata/project`, el canario real bob (el paquete real más pequeño; un fallo suyo dice
  `canario (bob):`) y el paquete sintético `tepache-tiny`. El binario de este último está en
  `testdata/fixtures/tiny/` y la prueba lo compila estático para amd64 y arm64, arma su release
  (tar.gz y `SHA256SUMS`), lo sirve en local en su URL de `github.com` y genera su lockfile con
  `lock`. aqua, buf y fnm siguen en `testdata/project` como fixtures de las pruebas unitarias y
  de la vista previa del sitio, pero los E2E ya no los bajan ni los compilan.
- arm64 se prueba en una sola suite (trixie) y amd64 en todas: `TestE2ERepo`, y `TestE2ELevel2`
  con un escenario de todas las suites en amd64 y otro de trixie en las dos arquitecturas.
  `TestE2ESite` prueba solo amd64. La matriz suite × arquitectura de los paquetes reales, con
  arm64 nativo, ya la cubre GitHub.
- Todos los escenarios E2E de antes siguen. Lo que se redujo es la amplitud: suites ×
  arquitecturas y paquetes reales.

### Falsos positivos verificados de lintian (constitución 1.13.0)

Las etiquetas de seguridad, licencia y copyright siguen sin poder silenciarse con
`lintian_overrides`. La única excepción es un **falso positivo verificado** de una etiqueta de
seguridad que esté en `lintian.false_positive_tags` de `config/debfactory.yaml` (hoy solo
`embedded-library`). Las etiquetas de licencia o copyright nunca entran en esa lista: la
configuración lo rechaza.

El manifiesto lo declara así:

```yaml
lintian_false_positives:
  - tag: embedded-library
    path: /usr/bin/atuin
    context: libyaml          # lo que lintian imprime entre la etiqueta y la ruta
    reason: lintian matches the libyaml error messages, but atuin has no copy of the C libyaml.
    evidence: Cargo.lock of v18.25.1 parses YAML with yaml-rust2 (pure Rust) and has no libyaml crate.
```

- La validación exige que la etiqueta esté en `lintian.false_positive_tags`; la ruta es la del
  archivo instalado y la evidencia tiene que poder comprobarse, por ejemplo con el lockfile de
  dependencias de upstream en el tag.
- La herramienta escribe el override en el paquete, con el motivo y la evidencia como comentario.
  El chequeo de overrides prohibidos (`--show-overrides`) lo acepta solo para esa etiqueta y esa
  ruta, en `build`, en `level2 build` y en `accept`. En nivel 2 el override va además en
  `debian/`, y el manifiesto tiene que declararlo igual.
- Se revisa en la PR como cualquier cambio de manifiesto. Un hallazgo real (una copia embebida de
  verdad) no se silencia: ante la duda, el paquete no se publica.
- `debfactory lint` suelto (sin manifiesto) no conoce los falsos positivos, así que sobre un
  paquete que los declara falla igual que antes.

### Bibliotecas embebidas declaradas (constitución 1.16.0)

Un hallazgo real de `embedded-library` en un binario oficial de **nivel 1** se puede aceptar
por paquete, cuando upstream no publica un binario que enlace la biblioteca del sistema (caso:
zig, cuyo binario oficial enlaza LLVM con zlib estático). Las etiquetas de licencia o copyright
siguen sin poder silenciarse nunca.

La configuración (`config/debfactory.yaml`) lista las bibliotecas que admiten la excepción, cada
una con el patrón que extrae su versión del binario (exactamente un grupo de captura):

```yaml
lintian:
  embedded_libraries:
    zlib: '(?:deflate|inflate) ([0-9]+\.[0-9]+(?:\.[0-9]+)*) Copyright'
```

El manifiesto la declara así:

```yaml
embedded_libraries:
  - library: zlib             # el nombre que da lintian: embedded-library zlib [usr/bin/zig]
    version: 1.3.1
    path: /usr/bin/zig
    reason: The official binary links LLVM statically with zlib; upstream publishes no build linked against the system zlib.
```

- La validación exige nivel 1, una biblioteca de `lintian.embedded_libraries` y la ruta absoluta
  de un archivo. Una biblioteca sin patrón en la configuración no se puede declarar.
- En cada construcción, la herramienta busca el patrón en ese archivo del paquete: si no
  encuentra la biblioteca, o encuentra otra versión, la versión falla. Una actualización de
  upstream que cambie la copia embebida obliga a actualizar el manifiesto en una PR.
- El override va al paquete con la biblioteca, la versión y el motivo como comentario. El chequeo
  de overrides prohibidos lo acepta solo para `embedded-library` de esa biblioteca en esa ruta.
- La página del paquete muestra "Copia embebida: zlib 1.3.1" en sus datos, y `llms.txt` lo dice
  en la línea del paquete, mientras la versión publicada sea la del manifiesto.
- **Si se publica una vulnerabilidad** de la versión embebida que afecte al paquete, la versión
  publicada se retira (`debfactory retire <pkg> <versión> --reason …`) hasta que upstream publique
  un binario corregido.

## 12. Binario publicado de la herramienta

Los jobs hospedados de `packages` ya no compilan debfactory: cada compilación bajaba otra vez Go
y unos 100 MB de módulos, en cada uno de los decenas de jobs de una ejecución (y un corte del
proxy de Go tumbaba un job). Ahora bajan el binario de su arquitectura del release
`tool-<commit>` de `opentepache/debfactory` y, antes de usarlo, verifican su atestación con
`gh attestation verify`:

- firmada por el workflow `opentepache/debfactory/.github/workflows/tool.yml`;
- desde el commit exacto de `debfactory.version` (`--source-digest`) y en `main`
  (`--source-ref refs/heads/main`);
- en un runner de GitHub (`--deny-self-hosted-runners`).

El workflow `tool.yml` corre en cada push a `main` de `debfactory` (y a mano con *Run workflow*).
Su job `build`, sin escritura del repositorio, compila para amd64 y arm64 con la versión de Go de
`go.mod`, `CGO_ENABLED=0`, `-trimpath` y el commit en `-ldflags`, y atesta los dos binarios. El
job `release`, que no hace checkout, los publica con un `SHA256SUMS`. Un release publicado no se
reemplaza.

La receta es reproducible: `just tool-install` baja el binario amd64 del release, lo vuelve a
compilar en la PC con la misma receta (`GOTOOLCHAIN` con la versión de `go.mod`, aunque la PC
tenga otra) y falla si no es idéntico byte a byte. Así la PC no confía solo en GitHub.

`ci-lint` exige en las plantillas que ningún job compile (`go build` o `actions/setup-go`) y que
todo job que lea `debfactory.version` verifique el binario con esas condiciones. Solo el `plan`
de `pr.yml` sigue haciendo checkout del código de la herramienta: compara la versión anterior de
`debfactory.version` con la nueva (§11). El runner propio no cambia: usa la versión instalada en
`/srv/debfactory/tools/<commit>/`.

| Situación | Qué hacer |
|---|---|
| Un job falla con `no hay release tool-<commit>` | El commit de `debfactory.version` no pasó por `main` de `debfactory` o su workflow `tool` falló. Relánzalo (*Run workflow* sobre `main` publica el `HEAD`); un commit que ya no es el `HEAD` necesita un push nuevo a `main` y fijar ese commit. |
| `tool-install` dice que el release no es idéntico | No fijes ese commit. Compara `go version -m` de los dos binarios (versión de Go, `vcs.modified`, ajustes) y abre un issue: algo en la receta dejó de ser reproducible. |


## 13. Prioridad como backports

Cada `Release` lleva `NotAutomatic: yes` y `ButAutomaticUpgrades: yes`, como backports: apt da
prioridad 100 a los paquetes del repositorio, así que si la distribución tiene un paquete con el
mismo nombre (hoy atuin, fzf, lazygit, neovim y uv en alguna suite) instala el suyo, y lo que se
instaló de aquí se sigue actualizando desde aquí. Así el repositorio no reemplaza por su cuenta
nada de la distribución (sin frankendebian).

Para pedir el de OpenTepache, cada suite publica `Suite: <suite>-<origin en minúsculas>`
(`trixie-opentepache`) con el `Codename` de siempre (`trixie`): la línea de `sources.list` de los
usuarios no cambia, y `apt install -t trixie-opentepache neovim` instala el del repositorio. La
página de cada paquete da la orden con la suite leída del archivo `.sources`, y la portada explica
la prioridad en "Why you can trust these packages". `repo verify` exige los cuatro campos.

Al instalar la versión de la herramienta que lo introduce, los `Release` servidos no cambian hasta
la siguiente generación: tras integrar el PR de `packages` que la fija, lanza `refresh` (Actions →
main → Run workflow) para regenerar, firmar, sincronizar y subir el sitio.

## 14. Estadísticas de descargas (fase 018)

Una vez al día, `debfactory stats collect` pide a Cloudflare cuántas veces se bajó cada `.deb` y
guarda en la PC solo totales por día, paquete, versión y arquitectura (`<data>/stats/days/`). Los
paquetes y los equipos de los usuarios no envían nada, y nunca se pide ni se guarda una IP, un país
ni otro dato por persona.

**Qué mide**: descargas completas. No son usuarios ni instalaciones: cada equipo, cada actualización
y cada contenedor nuevo suman. «Con APT» son los clientes `Debian APT-HTTP` y `Apt-Cacher-NG`;
«otros» son navegadores, bots y pruebas propias. Las pruebas propias que usan `apt` contra el
repositorio público cuentan como APT.

### Activarla (una vez)

1. En Cloudflare, crea un token con un solo permiso, Zone · Analytics · Read, limitado a la zona
   `opentepache.org`. Guárdalo sin que quede en el historial del shell:

   ```sh
   sudo sh -c 'umask 077; printf "Token: "; stty -echo; read -r t; stty echo; echo; printf %s "$t" > /etc/credstore/debfactory-stats'
   ```

2. Instala la versión de la herramienta y las unidades: `just tool-install` y `sudo ci/host/setup.sh`
   con sus opciones de siempre. `tool-install` mueve también `/srv/debfactory/tools/current`, la
   versión que usa este servicio.
3. Escribe `/srv/debfactory/stats/config.yaml` (no lleva secretos). Sin este archivo la función está
   apagada:

   ```yaml
   schema: 1
   provider: cloudflare
   zone: <id de la zona>
   host: apt.opentepache.org
   # backup: "r2:<bucket-privado>/stats"   # opcional
   ```

4. `sudo systemctl enable --now debfactory-stats.timer` y, para no esperar al día siguiente,
   `sudo systemctl start debfactory-stats.service`. La primera corrida recoge los 31 días que
   Cloudflare conserva; los más antiguos son estimados, porque llegan de un muestreo.

`backup` tiene que ser un bucket **privado** al que llegue el `rclone.conf` de `dfpub`; uno que sirva
el sitio se rechaza. Sin él, el historial solo existe en la PC y cada corrida lo avisa. Para
restaurar: `rclone copy <backup> /srv/debfactory/data/stats` como `dfpub`, con el temporizador
parado.

### Uso

`just stats` da el informe de los últimos 30 días; `just stats --days 7`,
`just stats --package uv` y `just stats --json` lo cambian. No usa la red. Avisa de los días sin
datos, sin recoger, estimados o sin separar.

### Si falla

Un día que falla queda pendiente y se recoge en la siguiente corrida; un día guardado no se vuelve a
pedir, salvo una vez si se guardó antes de reconocer los paquetes de nivel 2 (`days/*.fix.json`). Nada de esto afecta a la publicación. Si el día pendiente más antiguo terminó hace más de 3
días, `ci main` o `ci refresh` abre un issue (sin cifras) y lo cierra al ponerse al día. Un hueco de
más de 31 días no se recupera: se guarda como «sin datos», nunca como cero. Los detalles están en
`journalctl -u debfactory-stats.service`, y `just ci-doctor` revisa la instalación.

Para apagarla: `sudo systemctl disable --now debfactory-stats.timer`, quita `config.yaml` y mueve
`<data>/stats/meta.json` a otro sitio, para que no se avise del atraso.

## 15. Versiones que traen las distribuciones (fase 021)

La tabla de cada página de paquete compara la versión de aquí con la de Debian y Ubuntu. Cada domingo,
`debfactory site distro` las consulta en `qa.debian.org` y `people.canonical.com` (públicos, sin
credenciales) y guarda `<data>/site/distro.json`; el siguiente `site export` lo incluye en
`site.json`. Solo envía los nombres de los paquetes. `setup.sh` activa el temporizador.

- **Para no esperar al domingo**: `sudo systemctl start debfactory-distro.service`. Se publica con la
  siguiente ejecución del flujo o con un `refresh`.
- **Si falla** una distribución, conserva sus datos con su fecha, que la página muestra. Se ve en
  `journalctl -u debfactory-distro.service`. Nunca detiene una publicación.
- **Un paquete con el mismo nombre que otro programa** de la distribución se agrega a `distroNames`,
  en `internal/site/distro.go` (hoy, `yq` → `yq-go`).
