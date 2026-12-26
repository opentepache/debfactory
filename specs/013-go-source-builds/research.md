# Research: Nivel 2 para programas en Go

Decisiones de diseño de la fase 013. Cada una dice qué se eligió, por qué y qué se descartó.
Las referencias `archivo:línea` son del estado de `main` en 95ce58b.

## D1. Toolchain: dl.google.com con firma GPG de Google

**Decisión**: el manifiesto declara el toolchain como hoy (`toolchain:` de la fase 009), sin
campos nuevos:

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
```

- El sha256 por arquitectura queda en el lockfile en el primer `lock`, como el de Zig. go.dev
  publica el mismo valor en `https://go.dev/dl/?mode=json`; el plan no lo consulta, pero la guía
  lo menciona como comprobación independiente.
- Cada archivo tiene una firma separada `.asc` en el mismo host. Comprobado con go1.27.5
  linux-amd64: la hace la subllave `0E225917414670F4442C250DFD533C07C264648F` de la llave
  "Google Inc. (Linux Packages Signing Authority)", cuya llave primaria es
  `EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796`, y `gpgv` la acepta. La llave pública es la de
  `https://dl.google.com/linux/linux_signing_key.pub`.
- `verifyGPG` (`internal/supply/signature.go:152`) ya acepta la firma de una subllave cuando el
  fingerprint fijado es el de la primaria (campo 11 de `VALIDSIG`). No hace falta código nuevo.

**Por qué dl.google.com y no go.dev/dl**: `go.dev/dl/…` redirige a `dl.google.com`, y
`internal/fetch` solo sigue una redirección si los dos hosts están permitidos
(`fetch.go:49-62`). `semantic.go:280` exige además que la firma esté en el host del toolchain.
Con `dl.google.com` en las dos URLs no hay redirección ni hace falta cambiar esas reglas.

**Alternativas descartadas**:
- *Solo el sha256 del JSON de go.dev, sin firma*: agrega una consulta en cada `lock` y es menos
  que la firma, que sí existe.
- *Bajar el toolchain como módulo `golang.org/toolchain` con la base de checksums de Go*: es lo
  que hace `GOTOOLCHAIN=auto`. Ese camino no lo verifica la herramienta, sino el propio `go`, y
  no sirve para la guía de terceros.

## D2. Disposición del toolchain: `bin/` en el PATH

**Decisión**: el contenedor de compilación pone en el PATH tanto `/opt/toolchain/bin` como
`/opt/toolchain`. El archivo de Go trae `go/bin/go`, que tras `--strip-components=1` queda en
`/opt/toolchain/bin/go`. Zig deja `zig` en la raíz. Las dos rutas cubren ambos casos sin campo
nuevo en el manifiesto.

Se aplica lo mismo en:
- `srcbuild.Build` (`srcbuild.go:197`).
- El contenedor que resuelve dependencias (D3).
- La guía de recompilación: el bucle de enlaces simbólicos recorre `/opt/toolchain/*` y
  `/opt/toolchain/bin/*`, y `tar -xf` detecta solo el formato, gz o xz.

Se borra `ToolchainBinary` (`toolchain.go:87`), que no se usa y fija la idea de que el binario
está en la raíz.

**Alternativa descartada**: un campo `toolchain.bin_dir`. Con dos casos conocidos, las dos rutas
fijas cubren todo sin ampliar el esquema.

## D3. Resolución de módulos: `go mod vendor` en un contenedor, más verificación propia

**Decisión**: `debfactory lock`, y la preparación de cada build, obtienen los módulos así:

1. **Contenedor con red**: la misma imagen mínima que hoy usa Zig (Debian trixie con
   ca-certificates), corriendo con el uid del host, con el fuente y el toolchain del host
   montados. Dentro corre `go mod vendor -o /out/vendor` con:
   - `GOTOOLCHAIN=local`
   - `GOFLAGS=-mod=mod`
   - `GOPROXY=https://proxy.golang.org`
   - `GOSUMDB=sum.golang.org`
   - `GONOSUMDB=`, `GOPRIVATE=`, `GOINSECURE=` vacías
   - `GOMODCACHE=/cache/gomod`, `GOCACHE=/tmp/gocache` y `HOME=/tmp`

   `go` comprueba cada descarga contra `go.sum` y contra la base de checksums pública, y falla
   si algo no coincide.
2. **Verificación independiente en la herramienta**, sin confiar solo en `go`:
   1. Se lee `vendor/modules.txt`: la lista de módulos con ruta, versión y reemplazo.
   2. Por cada módulo se busca su `.zip` en `/cache/gomod/cache/download/<ruta escapada>/@v/`.
   3. Se calcula su hash `h1:` (el algoritmo `dirhash.Hash1` de Go: sha256 de la lista ordenada
      de `sha256  nombre` de cada archivo del zip).
   4. Se exige que sea igual a la línea `<ruta> <versión> h1:…` del `go.sum` de upstream.

   Un módulo sin línea en `go.sum` o con otro hash falla, nombrando el módulo y los dos valores
   (`HashMismatchError`, como en Zig).
3. **Reemplazos locales** (`=> ./x`): no tienen hash en `go.sum`. Vienen del árbol del fuente, ya
   comparado contra el tag; se registran en el lockfile sin `url` ni hash y no se descargan.
4. **Componente**: el árbol `vendor/` resultante es el componente `vendor` (D4).
5. **Reemplazo hacia otro módulo** (`# a v1.0.0 => b v2.0.0` en `modules.txt`): el hash se busca
   en `go.sum` con `b v2.0.0` y el zip en la caché de `b`. En el lockfile, `Name` y `Version` son
   los del módulo original (`a v1.0.0`), y `URL`, `Hash` y `SHA256` son los del reemplazo, porque
   eso es lo que se baja y se compila. Las licencias se buscan en `vendor/a`, que es donde Go deja
   el código del reemplazo.

Así la lista de módulos es exactamente la que `go build -mod=vendor` necesita y acepta (FR-004).
El hash lo comprueban tanto `go` como la herramienta (FR-001, principio III).

**Lo que se baja y no se redistribuye.** Para resolver el grafo, `go` baja los `go.mod` de los
módulos que no aportan paquetes, y puede bajar el zip de alguno que al final no se vendoriza.
- **Verificación:** `go` comprueba cada uno contra `go.sum` y contra la base de checksums. El
  `go.sum` de upstream se monta de solo lectura (o se compara su sha256 antes y después): si `go`
  necesitara agregar una línea, falla con `go.sum cambió al vendorizar: upstream no lo tiene
  completo`. Así ninguna descarga queda sin hash declarado por upstream.
- **Redistribución:** no entran al paquete fuente ni al binario.

Por eso no van al lockfile ni pasan por el gate de licencias. La constitución exige registrar y
pasar por el gate las dependencias que se incluyen en el paquete fuente (III y IV), y el
componente `vendor` es exactamente ese conjunto. El sha256 del componente en el lockfile fija su
contenido.

**Implementación**: un paquete nuevo y puro, `internal/gomod`, sin red ni contenedores y probado
con fixtures:
- leer la línea `go` de `go.mod`;
- leer `go.sum` y `vendor/modules.txt`;
- escapar rutas de módulo (mayúsculas como `!x`);
- calcular `h1:` de un zip.

Se implementa sin `golang.org/x/mod`: son unas 150 líneas, y no agregar dependencias encaja con
el principio IX. `internal/supply/gomod.go` tiene el resolvedor con el contenedor, como
`zigdeps.go`.

**Alternativas descartadas**:
- *`go mod download` de todo `go.sum`*: incluye módulos que no aportan ningún paquete (los de las
  pruebas de las dependencias, versiones viejas que solo sirven para el grafo). Infla el paquete
  fuente y el gate de licencias, y aun así hay que construir `vendor/`.
- *Hacer el vendor en el host*: el host tiene otro Go (el de la herramienta) y su propia
  configuración. El contenedor aísla `GOPROXY`, `GOFLAGS` y la caché, igual que con Zig.
- *Hacer sitio a un `vendor/` que ya trae upstream*: queda fuera del alcance (D4).

## D4. El componente se llama `vendor`

**Decisión**: el paquete fuente lleva `<nombre>_<versión>.orig-vendor.tar.xz`, hecho con
`srcpkg.BuildComponent` (reproducible: rutas ordenadas, dueño 0:0, mtime fijo y modos
normalizados).
- `dpkg-source` lo desempaca en `<árbol>/vendor/`, justo donde `go build -mod=vendor` lo busca,
  así que `debian/rules` no tiene que mover nada.
- Si el tarball de upstream ya trae `vendor/` (lazydocker, k3d), no se usa ni se confía en él:
  `go mod vendor -mod=mod` regenera el árbol desde `go.mod` y `go.sum`, cada módulo se verifica
  como en D3, y el componente sustituye al `vendor/` del `.orig` (lo borra la herramienta al armar
  el fuente y `dpkg-source -x` al extraerlo). `GOWORK=off` en la descarga y en la compilación,
  porque un `go.work` impide `go mod vendor` y describe otro conjunto de módulos (2026-12-26;
  antes `lock` fallaba). Los módulos de ese `vendor/`, y los de cualquier otro del árbol, pasan
  también el gate de licencias, porque se redistribuyen dentro del `.orig`.
- Si el conjunto vendorizado no tiene ningún módulo que bajar, `lock` falla con `<p> <v>: no hay
  módulos externos que vendorizar; quita deps del manifiesto`. Sin `deps` no hay componente, y
  `debian/rules` no usa `-mod=vendor` (contrato §2).

**Alternativa descartada**: un nombre como `gomod`, que obligaría a cada `debian/rules` a pasar
`-mod=vendor` con otra ruta o a mover el directorio.

## D5. Lockfile: `vendor_sha256` y una vista común de componentes

**Decisión**:
- Se agrega `VendorSHA256` (`vendor_sha256`) a `lock.Entry`, junto a `ZigdepsSHA256`, y un
  método `Entry.Components() map[string]string` que devuelve `{"zigdeps": …}` o
  `{"vendor": …}`, según el campo que tenga valor.
- Los cinco sitios que hoy nombran "zigdeps" usan esa vista:
  - `lock2.go:168`
  - `level2.go:469-476`
  - `hosted.go:212-216`
  - `repo/inputs.go:193-206`
  - `ci/accept.go:396-399`
- `wellFormed` exige que haya a lo sumo uno de los dos campos (no conoce el manifiesto). La
  coincidencia con `deps.manager` la comprueban `lockLevel2` y `level2Extras`:
  `Entry.Components()` MUST tener exactamente la clave `managerFor(m).Component()`, o ninguna si
  el gestor no produjo componente. Si no, la versión falla con `lockfile: tiene <clave>, el gestor
  <manager> usa <componente> (ejecuta lock)`.
- Para Go, `lock.Dep` se usa así:

  | Campo | Para Go |
  |-------|---------|
  | `Name` | Ruta del módulo |
  | `Version` | Versión del módulo (campo nuevo, vacío en Zig) |
  | `URL` | `https://proxy.golang.org/<ruta escapada>/@v/<versión>.zip`; vacío en reemplazos locales |
  | `Hash` | El `h1:` de `go.sum` |
  | `SHA256` | El sha256 del `.zip` |

  El orden por `Hash` se mantiene para los dos gestores. Un reemplazo local no tiene hash; se
  ordena por `Name` después de los demás.

Así, el lockfile y el `.deb` de ghostty no cambian (FR-013, SC-006): sigue leyéndose
`zigdeps_sha256`.

**Alternativa descartada**: un mapa genérico `components:` que sustituya a `zigdeps_sha256`.
Es más limpio, pero obliga a migrar el lockfile de ghostty en `packages` y a convivir con los dos
formatos durante la transición. Si aparece un tercer gestor, se hace esa migración.

## D6. Un gestor de dependencias por lenguaje, detrás de una interfaz

**Decisión**: en `internal/build`, una interfaz pequeña que hoy está implícita en `resolveDeps`:

```go
type depsManager interface {
    Component() string                    // "zigdeps" | "vendor"
    Resolve(ctx, src, toolchain, cache string, m *manifest.Manifest, want []lock.Dep) (out string, deps []lock.Dep, err error)
    DepDir(out string, d lock.Dep) string // dónde buscar las licencias de d
    BuildEnv() []string                   // variables fijas del contenedor de compilación (D8)
}
```

- `zigManager` envuelve el código actual sin cambiar su resultado. `goManager` usa D3.
- `lockLevel2`, `level2Extras` y `depsLicenses` eligen el gestor por `m.Deps.Manager`. Hoy nada
  mira ese campo: todo da Zig por hecho.
- `Env.ZigFetcher` pasa a `Env.DepsFetcher`, una fábrica por gestor, para que las pruebas
  inyecten un resolvedor falso de Go como hoy inyectan `fakeZig`.

**Alternativa descartada**: `if manager == "go"` dentro de cada función. Repetiría la decisión
en cinco sitios y haría más difícil el tercer gestor.

## D7. Versión de Go: la línea `go` de `go.mod` manda

**Decisión**: antes de resolver, `lock` y el build leen la línea `go` del `go.mod` de upstream.
Si pide una versión mayor que `toolchain.version`, fallan con:

```
go.mod de lazysql 0.8.0 pide Go 1.28.0; el manifiesto declara 1.27.5 (sube toolchain.version y ejecuta lock)
```

La línea `toolchain` se ignora: es solo una sugerencia y, con `GOTOOLCHAIN=local`, `go` usa el
toolchain declarado si cumple la línea `go` (FR-003).

La comparación de versiones de Go (`1.27`, `1.27.0`, `1.27rc1`) se implementa en
`internal/gomod`, siguiendo las reglas de go.dev/doc/toolchain: `1.27` < `1.27rc1` < `1.27.0`.

## D8. Entorno de compilación: en `debian/rules` y, por defensa, en el contenedor

**Decisión**: las opciones que hacen reproducible el binario van en el `debian/rules` del
paquete, porque viajan en el paquete fuente y un tercero las recibe sin hacer nada (FR-009,
FR-011):

```make
export GOTOOLCHAIN := local
export GOFLAGS := -mod=vendor -trimpath -buildvcs=false
export GOPROXY := off
export CGO_ENABLED := 0
export GOCACHE := $(CURDIR)/debian/.gocache
export GOPATH := $(CURDIR)/debian/.gopath
```

Además, el gestor `go` aporta `GOTOOLCHAIN=local` y `GOPROXY=off` al entorno del contenedor de
compilación (`depsManager.BuildEnv`):
- No cambian ni un bit del resultado: solo impiden cambiar de toolchain o bajar algo.
- Cumplen FR-002 aunque un `debian/rules` lo olvide.
- La red cortada sigue siendo la barrera de fondo (FR-006).

La guía las exporta también antes de `dpkg-buildpackage`.

Que el binario no traiga telemetría (SC-002) depende de las `ldflags` de `debian/rules`: el
endpoint solo existe si upstream lo inyecta con `-X main.telemetryEndpoint=…`, y el
`debian/rules` de lazysql no lo hace. Es decisión del manifiesto, no de la herramienta.

`dh_dwz` no entiende el DWARF comprimido de Go; los paquetes en Go lo anulan
(`override_dh_dwz:` vacío). Se documenta en la plantilla del fixture y en operacion-ci.md.

**Alternativa descartada**: poner todo el entorno solo desde la herramienta. Un tercero que
recompila con `dpkg-buildpackage` no lo tendría, y sin `-trimpath` las rutas del build entran en
el binario: su `.deb` sería distinto (SC-004).

## D9. Licencias: el árbol de cada módulo en `vendor/`

**Decisión**: `depsLicenses` busca los textos en `depsManager.DepDir(out, d)`:
- Zig: `<out>/<hash>`, como hoy.
- Go: `<out>/vendor/<ruta del módulo>`.

`go mod vendor` copia a cada módulo vendorizado los archivos de metadatos de la raíz del módulo
y de los directorios intermedios: LICENSE, COPYING, NOTICE, PATENTS y otros. Las reglas de
búsqueda de hoy (`depLicenseTexts`: raíz y `LICENSES/`) bastan.
- Un módulo anidado (por ejemplo `a/b` y `a/b/c`) se lee solo en la raíz de su propio
  directorio, así que no mezcla licencias.
- Las excepciones usan la ruta del módulo como `dependency`. El patrón del esquema se amplía a
  `^[A-Za-z0-9_.@~/+-]+$`, igual que la clave de `deps.skip`.
- Cada excepción MUST corresponder a un módulo resuelto, como hoy.

**`debian/copyright`**: lo escribe el mantenedor, como en ghostty (`Files: vendor/*`). Para
facilitarlo, `lock` imprime al final la lista de módulos con sus licencias detectadas, agrupada
por licencia. Generar `debian/copyright` desde la herramienta queda fuera: la fase 009 decidió
que lo escribe el mantenedor y se revisa en el PR.

`deps.skip` y `deps.exclude_paths` no aplican a Go: el conjunto vendorizado ya es el mínimo. La
validación semántica los rechaza con `manager: go`, en lugar de ignorarlos en silencio.

## D10. Pruebas sin servicios reales y e2e con uno pequeño

**Decisión**:
- **Unitarias**:
  - `internal/gomod`: fixtures en `testdata/gomod/` con `go.sum`, `modules.txt` y zips pequeños
    con su `h1:` precalculado (comprobado una vez con `go mod download -json`).
  - `internal/supply/gomod_test.go`: con un resolvedor falso que escribe un `vendor/` y una
    caché de zips, comprueba el hash correcto, el hash distinto, el módulo faltante en
    `go.sum` y el reemplazo local.
  - `internal/build`: lock y build de nivel 2 con `manager: go` y el resolvedor falso, que
    comprueban el componente `vendor`, el lockfile y las licencias.
- **Integración**, sin red: `internal/repo` publica un paquete con el componente `vendor`
  (generalizando `installLevel2With`), y `internal/ci` hace la aceptación de la PC con
  `vendor_sha256`.
- **e2e** (`just e2e`, que ya baja toolchains reales):
  - Fixture `testdata/fixtures/level2-go/tepache-hello-go`: un programa mínimo que importa
    `github.com/google/shlex` (Apache-2.0, sin dependencias).
  - Doble compilación en trixie/amd64, la guía de recompilación paso a paso y una comparación
    de sha256.
  - Como `level2-zig`, el fixture se limita a trixie y amd64 para acotar el tiempo.

**Alternativa descartada**: un proxy de módulos falso con `httptest` en el e2e. Probaría menos
que el camino real, y el e2e ya depende de la red para el toolchain.

## D11. Procedencia y documentación

- `supply.DepsReport` gana `Manager` (`zig` o `go`, omitempty). La página de procedencia muestra
  "Dependencias (go): 66 módulos verificados". `ToolchainReport` ya es genérico (FR-012).
- `build-paths.txt` suma `internal/gomod/`.
- `docs/operacion-ci.md`:
  - §9 y §10 pasan de "dependencias de Zig" a "dependencias del lenguaje", con un apartado para
    Go: manifiesto, `debian/rules` de ejemplo, licencias y versión de Go.
  - La guía de recompilación de `packages` (fixture `testdata/project/docs/recompilar-nivel2.md`)
    aprende la firma `.asc` y `bin/`.
- `debian/upstream/toolchain` puede expresar la firma GPG: `gpg_fingerprint`, `gpg_key` (la
  llave en el propio paquete fuente, `debian/upstream/toolchain-key.asc`) y `asc` por
  arquitectura. Así el tercero verifica sin bajar la llave de otro sitio (contrato en
  `contracts/level2-go.md`).

## Riesgos

- **Reproducibilidad de Go entre arquitecturas de host**: la doble compilación de cada
  arquitectura corre en la misma máquina, así que no se compara amd64 contra arm64. Go es
  reproducible con `-trimpath` y el mismo toolchain; si una versión no lo fuera, la doble
  compilación lo detecta y no se publica (principio VII).
- **Disponibilidad de proxy.golang.org**: si no responde, `lock` o la preparación fallan y se
  reintenta en la ejecución siguiente, igual que con cualquier descarga de upstream.
- **Tamaño**: el `vendor/` de lazysql pesa decenas de MB sin comprimir (drivers de bases de
  datos y SQLite en Go). Es similar al componente de ghostty.
