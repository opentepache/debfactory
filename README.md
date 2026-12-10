# debfactory

*Español · [English](README.en.md)*

debfactory es la herramienta que construye, prueba, firma y publica **OpenTepache**
(<https://apt.opentepache.org/>), un repositorio APT con versiones recientes de software libre
que Debian y Ubuntu no ofrecen al día: herramientas de línea de órdenes y de desarrollo,
editores, terminales y otras aplicaciones, para amd64 y arm64. Cada paquete es un archivo de
datos (un manifiesto), sin código por paquete, y sale de la versión estable oficial de su
proyecto.

## Usar el repositorio

La portada, en inglés y en español, tiene el comando para agregarlo (detecta tu versión), el
fingerprint de la llave y una página por paquete. La
[guía de usuario](https://github.com/opentepache/packages/blob/main/docs/usuario.md) documenta
los mismos pasos, cómo volver a una versión anterior y cómo quitarlo.

Como backports, el repositorio tiene prioridad baja (`NotAutomatic` y `ButAutomaticUpgrades`):
si tu distribución también tiene un paquete, `apt` instala el suyo. El de OpenTepache se pide con
su suite propia, `<suite>-opentepache` (`Codename` es el de siempre, así que la línea de
`sources.list` no cambia), y lo que se instala de aquí se sigue actualizando desde aquí:

```sh
sudo apt install -t trixie-opentepache neovim
```

## Verificar un paquete

Cualquiera puede comprobar, sin credenciales, que un paquete publicado es el registrado en su
página de procedencia, que se compiló en GitHub Actions y que se reconstruye igual desde su
manifiesto:

```sh
debfactory verify atuin 18.25.1-0~tepache1 --suite trixie --arch amd64
```

La guía [Verificar un paquete](docs/verificar.md) explica qué demuestra cada paso en los
paquetes que reempaquetan el binario oficial (nivel 1) y en los que se compilan desde el código
(nivel 2), cómo obtener la herramienta en la versión con la que se publicó y cómo comprobarlo a
mano.

## Pedir un paquete

Abre un issue con la plantilla
[Solicitar un paquete](https://github.com/opentepache/packages/issues/new?template=solicitar-paquete.yml)
en `opentepache/packages`. Se acepta cualquier software libre con versiones estables que Debian
y Ubuntu no tengan al día y cuyo autor no mantenga un repositorio APT; los criterios completos
están en la [constitución](.specify/memory/constitution.md) (principios IV, V y VII). Si el
proyecto te es útil, dale una estrella en GitHub.

## Desarrollo

Las reglas del proyecto están en la [constitución](.specify/memory/constitution.md) y el diseño
de cada fase en [specs/](specs/).

**Dos repositorios** ([specs/004-split-repos](specs/004-split-repos/spec.md)). Este,
`opentepache/debfactory`, tiene la herramienta. Los manifiestos, la configuración, el estado
publicado y los workflows viven en
[`opentepache/packages`](https://github.com/opentepache/packages), que se clona al lado en
`../packages`: las recetas `just` trabajan sobre él (`DEBFACTORY_ROOT` lo cambia). Las pruebas
usan la copia congelada `testdata/project/`.

### Requisitos

Debian trixie con `trixie-backports`, `golang-1.26`, `just`, `qemu-user-binfmt` y Docker; para
publicar, además `aptly` y `rclone` (`sudo apt install aptly rclone`). La guía
paso a paso está en el [quickstart](specs/001-manifest-deb-builder/quickstart.md). `debfactory`
comprueba Docker y binfmt al empezar y sale con código 3 si falta algo.

### Componentes

**Manifiesto** (`packages/<nombre>/<nombre>.yaml`). Describe una herramienta: de qué release oficial se
descarga cada arquitectura, qué archivos instala y dónde, su licencia esperada, completions, man
pages, relaciones y suites excluidas. Lo valida un JSON Schema
([manifest.v1.schema.json](specs/001-manifest-deb-builder/contracts/manifest.v1.schema.json))
más reglas semánticas; los errores dicen archivo, campo y regla. Ejemplos en
[contracts/examples/](specs/001-manifest-deb-builder/contracts/examples/).
Orden: `debfactory validate [pkg…]`.

**Lockfile** (`packages/<nombre>/<nombre>.lock.yaml`). Guarda, por versión, el sha256 de cada artefacto,
del texto de licencia y del archivo de checksums upstream, y la fecha del release. Solo lo
escribe `lock`, que verifica contra los checksums upstream y pasa el gate de licencias antes de
escribir; el build nunca lo toca. Su diff se revisa en git.
Orden: `debfactory lock <pkg> [--force]` (y `--prune` para borrar versiones viejas).

**Configuración** (`config/`). Lo común a todos los paquetes: mantenedor, suites y sus imágenes,
arquitecturas, etiquetas de lintian que nunca se pueden silenciar, mapa de bibliotecas ELF a
dependencias y la allowlist de licencias
([config.md](specs/001-manifest-deb-builder/contracts/config.md)).

**Caché** (`~/.cache/debfactory/sha256/`). Descargas direccionadas por contenido: un archivo
solo entra en la caché después de verificar su hash, así que lo que hay en ella es válido por
definición. Se puede borrar en cualquier momento.

**Build**. Descarga y verifica, pasa el gate de licencias, ensambla el árbol con permisos y
fechas fijados, calcula `Depends` desde los ELF, genera copyright, changelog y overrides, y
empaqueta con nfpm. Dos builds de la misma versión dan el mismo `.deb` byte a byte. El resultado
va a `dist/` junto a un `build.json`.
Orden: `debfactory build <pkg> [--arch A] [--check-reproducible]` o `debfactory build --all`.

**lintian**. Corre en un contenedor `debian:trixie` sin red; un error no cubierto por un override
declarado en el manifiesto hace fallar el build. Los overrides de seguridad, licencia o copyright
están prohibidos por la configuración; la única salida para una etiqueta de seguridad es declarar
un falso positivo verificado (`lintian_false_positives`, solo para las etiquetas de
`lintian.false_positive_tags`, con ruta, motivo y evidencia; constitución 1.13.0). En nivel 1,
un paquete MAY declarar una copia embebida real de una biblioteca de
`lintian.embedded_libraries` (`embedded_libraries`, con versión, ruta y motivo; constitución
1.16.0): el build verifica la versión en el binario y el sitio la muestra.
Orden: `debfactory lint <deb…>` (el build ya lo ejecuta).

**Pruebas de instalación**. Para cada suite no excluida y la arquitectura del `.deb` (arm64 por
qemu): instala con apt, corta la red, ejecuta la orden de comprobación sin shell, verifica la
versión, purga y comprueba que no quedan archivos. Escribe `dist/<…>.test.json`.
Orden: `debfactory test <pkg> [--arch A] [--suite S]` o `debfactory test --all`.

**Repositorio APT**. Publica los `.deb` ya construidos y probados en un repositorio firmado
(suites configurables, hoy bookworm, trixie, forky, sid, noble, resolute y stonking; componente
`main`; amd64 y arm64). La fuente de
verdad es `repo/state.yaml` del repositorio `packages`, en git: cada publicación o retiro genera con aptly un árbol completo
y firmado, lo verifica y lo expone de golpe, así que nunca queda a medias. Conserva las últimas 3
versiones de cada paquete para que apt pueda volver atrás. `repo sync` lo sube con rclone a un
directorio local, a R2 o a cualquier S3 o VPS, en un orden que nunca deja índices apuntando a
archivos que faltan. La llave maestra vive fuera de línea; la PC solo tiene una subllave de firma
([operación de la llave](docs/operacion-llave.md)). Para el usuario final:
[guía de usuario](https://github.com/opentepache/packages/blob/main/docs/usuario.md).
Órdenes: `debfactory publish <pkg> [version]`, `debfactory retire <pkg> <version> --reason …`,
`debfactory repo sync <destino>`, `debfactory repo verify [--dest D]`, `debfactory repo rebuild`,
`debfactory repo status` ([cli.md](specs/002-signed-apt-repo/contracts/cli.md)).

**Pipeline**. GitHub Actions en dos niveles (fase 009). Los runners estándar gratuitos de GitHub
(`ubuntu-24.04` y `ubuntu-24.04-arm`, sin secretos) compilan los paquetes de los dos niveles, las
dos variantes de nivel 2 en jobs distintos, y prueban cada suite y arquitectura; cada artefacto
lleva una atestación. Las pull requests corren enteras ahí. La PC, con el único runner propio
(`debfactory-main`, usuario `dfpub`), verifica por su cuenta lo que llega a `main`
(atestaciones, doble compilación, lintian, reconstrucción del nivel 1 y prueba de humo amd64) y
solo entonces firma, publica, sincroniza, deja la entrada en `repo/audit.jsonl` y abre un PR de
estado que integra el mantenedor. Los fallos abren issues que se cierran solos al pasar; cada
semana se vuelven a firmar los índices (`Valid-Until` de 30 días). La versión de la herramienta
la fija `debfactory.version` en `packages` y el mantenedor la instala con `just tool-install`
(pruebas en verde, commit embebido). Si GitHub no está disponible, `ci main --local` hace todo en
la PC.
Órdenes: `debfactory ci main|pr|rebuild|retire|refresh|site|restore-state-pr|doctor` y
`debfactory version`
([cli.md](specs/003-ci-pipeline/contracts/cli.md); [operación](docs/operacion-ci.md)).

El **detector de versiones** (`debfactory ci watch`, fase 005) revisa cada día los releases de
cada paquete y propone las versiones estables nuevas (48 h después de publicarse) como PR, con
una GitHub App propia; el auto-merge es opcional por paquete y nunca cubre saltos de versión
mayor ni cambios de licencia
([specs/005](specs/005-upstream-release-watch/spec.md); [operación](docs/operacion-ci.md#6-detector-de-versiones-fase-005)).

El **sitio web** (fases 006 y 011) es la portada del repositorio en
`https://apt.opentepache.org/`: comandos para agregarlo, fingerprint y una página por paquete,
en inglés y en español (`/es/`), sin JavaScript. Lo genera y lo sube
[opentepache-site](https://github.com/opentepache/site), una aplicación aparte, desde el
`site.json` que exporta debfactory al final de cada `ci main`, `retire`, `refresh` y `site`
([specs/011](specs/011-site-app/spec.md); [operación](docs/operacion-ci.md#7-sitio-web-fases-006-y-011)).

El **pipeline incremental** (fase 010) amplía una versión publicada a una suite o arquitectura
nueva en GitHub, solo con sus combinaciones nuevas, y la PC verifica solo eso y repone lo
publicado desde su almacén. Un PR solo construye y prueba los paquetes que cambia: un cambio de
`debfactory.version` o de la configuración compartida no reconstruye nada y lo dice en avisos; la
comprobación completa de lo publicado solo se hace con la etiqueta `rebuild-all`
([specs/012](specs/012-rebuild-on-demand/spec.md)). El nivel 2 pasa lintian también en los `.deb` de GitHub y en el `.dsc` de la PC. Los issues de
fallo no se duplican y se cierran solos. `just tool-install` baja de ~38 a 15 minutos o menos
([specs/010](specs/010-incremental-fast-pipeline/spec.md);
[operación](docs/operacion-ci.md#11-pipeline-incremental-fase-010)).

### Atajos

```bash
just lock fnm                    # genera el lockfile
just build fnm                   # construye amd64 y arm64
just test fnm                    # prueba en todas las suites × 2 arquitecturas
just build-all                   # todos los paquetes
just check                       # gofmt, vet, pruebas unitarias e integración, ci-lint y validate (<= 4 min)
just e2e                         # E2E: compila el canario bob y el sintético tepache-tiny y prueba repo, sitio y nivel 2
just tool-install                # instala esta versión para los runners (árbol limpio y todas las pruebas)
just tool-install skip-tests     # lo mismo sin just check ni just e2e
just publish fnm                 # publica en el repositorio APT local
just sync r2                     # sube el repositorio al hosting y lo verifica
```

Las órdenes y sus códigos de salida están en
[cli.md](specs/001-manifest-deb-builder/contracts/cli.md).

### Agregar o actualizar una herramienta

1. Copiar [example.yaml](specs/001-manifest-deb-builder/contracts/examples/example.yaml) a
   `packages/<nombre>/<nombre>.yaml` y ajustarlo. Antes, comprobar que la herramienta no está al día en
   Debian estable, que su autor no tiene repositorio APT y que ningún repositorio APT comunitario
   gratuito y con condiciones confiables ofrece la versión actual (constitución V).
2. `just lock <nombre> && just build <nombre> && just test <nombre>`.

Para una versión nueva: cambiar `version`, volver `revision` a `1` y repetir el paso 2.

## Licencia

[MIT](LICENSE), la misma que [`opentepache/packages`](https://github.com/opentepache/packages).
El software empaquetado conserva la licencia de su proyecto.
