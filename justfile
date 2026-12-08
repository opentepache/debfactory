# Atajos de debfactory (specs/001-manifest-deb-builder/contracts/cli.md).
# La lógica vive en el binario; aquí solo se encadenan órdenes.

export GOTOOLCHAIN := "local"
export PATH := "/usr/lib/go-1.26/bin:" + env_var("PATH")

# Raíz del repositorio de paquetes (specs/004-split-repos, research D1): el
# clon hermano ../packages, o este mismo directorio hasta la migración.
# DEBFACTORY_ROOT la cambia. Las pruebas usan siempre testdata/project.
root := env("DEBFACTORY_ROOT", if path_exists("../packages") == "true" { "../packages" } else { "." })
project := "testdata/project"

# Compila bin/debfactory.
bin:
    go build -o bin/debfactory ./cmd/debfactory

# Construye <pkg> para amd64 y arm64, o solo para <arch>.
build pkg arch="": bin
    bin/debfactory build --root {{root}} {{pkg}} {{ if arch == "" { "" } else { "--arch " + arch } }}

# Construye todos los paquetes de packages/.
build-all: bin
    bin/debfactory build --root {{root}} --all

# Pasa lintian a los .deb de <pkg> que hay en dist/.
lint pkg: bin
    bin/debfactory lint --root {{root}} {{root}}/dist/{{pkg}}_*.deb

# Prueba la instalación de <pkg> en cada suite.
test pkg arch="": bin
    bin/debfactory test --root {{root}} {{pkg}} {{ if arch == "" { "" } else { "--arch " + arch } }}

# Genera o actualiza packages/<pkg>.lock.yaml.
lock pkg: bin
    bin/debfactory lock --root {{root}} {{pkg}}

# Valida todos los manifiestos.
validate: bin
    bin/debfactory validate --root {{root}}

# Comprobación de la herramienta (objetivo: <= 4 min; specs/010, FR-016): formato,
# vet, pruebas unitarias y de integración, ci-lint y validate de testdata/project.
# Ya no compila ni prueba los paquetes de testdata: eso lo hace `just e2e`.
check: bin
    #!/bin/sh
    set -eu
    start=$(date +%s)
    test -z "$(gofmt -l .)" || { gofmt -l .; echo "gofmt: hay archivos sin formatear"; exit 1; }
    go vet ./...
    go test ./...
    go test -tags integration ./internal/repo/ ./internal/sign/ ./internal/ci/
    just ci-lint
    bin/debfactory validate --root {{project}}
    echo "just check: $(( $(date +%s) - start )) s"

# Publica <pkg> (versión del manifiesto, o la indicada) en el repositorio APT.
publish pkg version="": bin
    bin/debfactory publish --root {{root}} {{pkg}} {{version}}

# Retira <version> de <pkg> de todas las suites.
retire pkg version reason: bin
    bin/debfactory retire --root {{root}} {{pkg}} {{version}} --reason "{{reason}}"

# Sincroniza el repositorio con <dest> y lo verifica.
sync dest: bin
    bin/debfactory repo sync --root {{root}} {{dest}}
    bin/debfactory repo verify --root {{root}} --dest {{dest}}

# Sirve el destino local en http://localhost:8080/.
serve: bin
    bin/debfactory repo serve

# Vista previa del sitio web (specs/006-repo-website) en dist/site/: el estado
# de testdata/project con una versión anterior de bob y una generación
# simulada, sin llave ni repositorio publicado. Para el sitio real de un
# destino: `debfactory site sync --dest D`.
site:
    #!/bin/sh
    set -eu
    DEBFACTORY_SITE_OUT="$PWD/dist/site" go test -count=1 -run '^TestPreview$' ./internal/site/ >/dev/null
    echo "$PWD/dist/site"

# Sirve la vista previa del sitio en http://127.0.0.1:8080/.
site-serve: site bin
    bin/debfactory site serve --dir dist/site --addr 127.0.0.1:8080

# Pruebas E2E del repositorio (SC-001, SC-003, SC-004) y del nivel 2
# (specs/008-source-builds: compilar, publicar, instalar y recompilar). El
# proyecto de prueba (el canario bob y el sintético tepache-tiny) se compila al
# arrancar (specs/010, research D8); arm64 se prueba en una sola suite.
# Objetivo de `just tool-install` completo: <= 15 min (SC-006).
e2e: bin
    go test -tags e2e -run 'TestE2E(Tiny|Repo|Lifecycle|Failures|SyncLocal|RebuildFromGit|Site|A11y|Level2|RebuildToolchain|Verify)' ./internal/repotest/ -timeout 120m -v

# Prueba E2E de la llave (SC-006).
e2e-key: bin
    go test -tags e2e -run TestE2EKey ./internal/repotest/ -timeout 30m -v

# Sincroniza a un bucket S3 real con una llave de prueba (T048). Usa las credenciales de rclone.
e2e-r2 dest="r2test": bin
    DEBFACTORY_E2E_R2={{dest}} go test -tags e2e -run TestE2ESyncR2 ./internal/repotest/ -timeout 30m -v

# --- Pipeline (specs/003-ci-pipeline/contracts/cli.md § justfile) ---

# Construye las imágenes de los runners (ci y pub) desde ci/runner/Dockerfile.
runner-image:
    #!/bin/sh
    set -eu
    . ci/runner/runner.env
    tag="${RUNNER_VERSION}-$(git rev-parse --short HEAD)"
    for t in ci pub; do
        docker build --pull --target "$t" \
            --build-arg RUNNER_VERSION="$RUNNER_VERSION" --build-arg RUNNER_SHA256="$RUNNER_SHA256" \
            -t "debfactory-runner:${tag}-${t}" ci/runner
    done
    echo "imágenes: debfactory-runner:${tag}-{ci,pub}"
    echo "para usarlas: DEBFACTORY_RUNNER_TAG=${tag} en /etc/default/debfactory-runner"

# Instala esta versión de debfactory para los runners (specs/004-split-repos,
# contracts/herramienta.md): árbol limpio, todas las pruebas, compilación con
# el commit embebido e instalación como root en /srv/debfactory/tools/<commit>/.
# Con skip-tests no corre `just check` ni `just e2e` (p. ej. cuando ya pasaron
# para ese commit); lo demás, incluida la comparación con el release, no cambia.
# Instala la herramienta (`just tool-install skip-tests`: sin pruebas).
tool-install mode="":
    #!/bin/sh
    set -eu
    case "{{mode}}" in
        "") tests=yes ;;
        skip-tests) tests=no ;;
        *) echo "tool-install: modo desconocido '{{mode}}' (el único es skip-tests)" >&2; exit 2 ;;
    esac
    if [ -n "$(git status --porcelain)" ]; then
        echo "tool-install: hay cambios sin commit; la versión no identificaría el código" >&2
        exit 1
    fi
    commit=$(git rev-parse HEAD)
    if [ "$tests" = yes ]; then
        just check
        just e2e
    else
        echo "tool-install: aviso: sin pruebas (skip-tests); $commit se instala sin just check ni just e2e" >&2
    fi
    out=$(mktemp -d)
    trap 'rm -rf "$out"' EXIT
    go build -trimpath -ldflags "-X debfactory/internal/version.Commit=$commit" -o "$out/debfactory" ./cmd/debfactory
    [ "$("$out/debfactory" version)" = "$commit" ] || { echo "tool-install: el binario no conoce su commit" >&2; exit 1; }
    dst=/srv/debfactory/tools/$commit/debfactory
    if [ -f "$dst" ]; then
        if cmp -s "$out/debfactory" "$dst"; then
            echo "tool-install: $dst ya está instalada"
            exit 0
        fi
        echo "tool-install: $dst existe con otro contenido; se reemplaza" >&2
    fi
    sudo install -D -m 755 -o root -g root "$out/debfactory" "$dst"
    echo "tool-install: instalada $dst"
    # Los jobs de packages usan el binario que publica .github/workflows/tool.yml
    # (release tool-<sha>): la PC lo reproduce con la misma receta y exige que
    # sea idéntico byte a byte.
    if gh release download "tool-$commit" --repo opentepache/debfactory --pattern debfactory-linux-amd64 --dir "$out" 2>/dev/null; then
        gov=$(sed -n 's/^go //p' go.mod)
        GOTOOLCHAIN=go$gov CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
            -ldflags "-X debfactory/internal/version.Commit=$commit" -o "$out/repro" ./cmd/debfactory
        if ! cmp -s "$out/repro" "$out/debfactory-linux-amd64"; then
            echo "tool-install: el release tool-$commit no es idéntico al binario reproducido en la PC" >&2
            exit 1
        fi
        echo "tool-install: release tool-$commit reproducido en la PC (idéntico)"
    else
        echo "tool-install: aviso: aún no hay release tool-$commit; lo publica el workflow tool.yml" >&2
        echo "  al llegar el commit a main, y sin él los jobs de packages fallan. Repite tool-install después." >&2
    fi
    echo "para usarla, en packages: echo $commit > debfactory.version  (y abre un PR)"

# Instala opentepache-site, el generador del sitio (specs/011-site-app,
# contracts/cli.md): baja el release vVERSIÓN (sin versión, el último),
# verifica su atestación (repositorio y workflow exactos), comprueba que dice
# esa versión y lo instala como root en /srv/debfactory/site/releases/<v>/.
# Solo entonces mueve el enlace current; si algo falla, current no cambia.
# Instala un release verificado de opentepache-site (sin versión, el último).
site-install version="":
    #!/bin/sh
    set -eu
    repo=opentepache/site
    asset=opentepache-site-linux-amd64
    tag="{{version}}"
    if [ -z "$tag" ]; then
        tag=$(gh release view --repo "$repo" --json tagName --jq .tagName)
    fi
    tag="v${tag#v}"
    v="${tag#v}"
    case "$v" in
        *[!0-9.]*|"") echo "site-install: versión no válida '$v' (X.Y.Z)" >&2; exit 2 ;;
    esac
    out=$(mktemp -d)
    trap 'rm -rf "$out"' EXIT
    gh release download "$tag" --repo "$repo" --pattern "$asset" --dir "$out"
    gh attestation verify "$out/$asset" --repo "$repo" \
        --signer-workflow "$repo/.github/workflows/release.yml"
    chmod 755 "$out/$asset"
    got=$("$out/$asset" version)
    [ "$got" = "$v" ] || { echo "site-install: el binario dice $got y se pidió $v" >&2; exit 1; }
    base=/srv/debfactory/site
    sudo install -D -m 755 -o root -g root "$out/$asset" "$base/releases/$v/opentepache-site"
    sudo ln -sfn "releases/$v" "$base/current.tmp"
    sudo mv -T "$base/current.tmp" "$base/current"
    echo "site-install: opentepache-site $v instalado en $base/current"
    [ -f "$base/config.yaml" ] || echo "site-install: aviso: falta $base/config.yaml (docs/operacion-ci.md)" >&2

# Comprueba la configuración de GitHub y de la PC (GH_TOKEN del mantenedor).
ci-doctor *args: bin
    bin/debfactory ci doctor --root {{root}} {{args}}

# Ejecuta en local lo mismo que el check de un PR.
ci-local-pr: bin
    bin/debfactory ci pr --root {{root}} --base origin/main

# Comprueba los scripts de ci/ (POSIX sh) y el hook.
ci-lint:
    #!/bin/sh
    set -eu
    for f in $(find ci -name '*.sh'); do sh -n "$f"; done
    if command -v checkbashisms >/dev/null; then checkbashisms $(find ci -name '*.sh'); else echo "ci-lint: falta checkbashisms (devscripts)"; exit 1; fi
    sh ci/runner/hooks/trusted-gate_test.sh
    sh ci/runner/launcher_test.sh
    sh ci/runner/dispatch_test.sh
    # Plantillas de workflows de packages (specs/009): sin secretos ni escritura
    # en runners hospedados, solo publish en la PC, acciones fijadas por sha.
    go test ./internal/ci -run 'TestWorkflow' -count=1
