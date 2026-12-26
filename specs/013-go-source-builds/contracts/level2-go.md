# Contrato: paquete de nivel 2 en Go

Lo que ve el mantenedor de `packages` y lo que recibe un tercero que recompila. Los mensajes son
el formato exacto; los valores entre `<>` cambian.

## 1. Manifiesto

```yaml
schema: 1
name: lazysql
version: 0.7.0
revision: 1
level: 2
justification: |
  The official binary embeds a telemetry endpoint that is enabled by default;
  a build from source has no endpoint and sends nothing.
# … resumen, descripción, licencia, source (tarball del tag), test …
toolchain:
  name: go
  version: 1.27.5
  url: https://dl.google.com/go/go{{version}}.linux-{{arch}}.tar.gz
  arch_map: {amd64: amd64, arm64: arm64}
  signing:
    gpg:
      fingerprint: EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796
      key_file: google-linux-signing-key.asc     # en packages/lazysql/
      file: https://dl.google.com/go/go{{version}}.linux-{{arch}}.tar.gz.asc
deps:
  manager: go
license_exceptions:
  - dependency: github.com/example/module
    licenses: [MPL-2.0]
    reason: the license text is in a NOTICE file the detector does not read
    file: NOTICE
```

Errores de validación (`debfactory validate`):

| Caso | Mensaje |
|------|---------|
| `deps` sin `toolchain` | `deps: requiere toolchain` |
| `manager: go` con otro toolchain | `deps.manager: con manager go, toolchain.name debe ser go (es <nombre>)` |
| `manager: go` con `skip` o `exclude_paths` | `deps.<campo>: no aplica con manager go (el conjunto vendorizado ya es el mínimo)` |

## 2. `debian/rules` (plantilla)

```make
#!/usr/bin/make -f
export GOTOOLCHAIN := local
export GOFLAGS := -mod=vendor -trimpath -buildvcs=false
export GOPROXY := off
export CGO_ENABLED := 0
export GOCACHE := $(CURDIR)/debian/.gocache
export GOPATH := $(CURDIR)/debian/.gopath

%:
	dh $@

override_dh_auto_build:
	go build -ldflags '-s -w -X main.version=$(DEB_VERSION_UPSTREAM)' -o _build/lazysql .

override_dh_auto_install:
	install -D -m 0755 _build/lazysql debian/lazysql/usr/bin/lazysql

override_dh_auto_test:
override_dh_dwz:

override_dh_auto_clean:
	rm -rf debian/.gocache debian/.gopath _build
```

`DEB_VERSION_UPSTREAM` sale de `include /usr/share/dpkg/pkg-info.mk` (arriba de los `export`).
El binario va a `_build/` y no a `debian/tmp/`, que `dh_prep` borra antes de instalar.
`debian/<p>.lintian-overrides` lleva `statically-linked-binary` con su motivo: Go enlaza estático
y, sin el golang de Debian, no hay `Built-Using` que exima el binario.

Sin `deps` (programa sin módulos externos): `GOFLAGS := -trimpath -buildvcs=false`; `GOPROXY=off`
mantiene la compilación sin descargas.

`go` no está en `Build-Depends`: lo pone el toolchain verificado en el PATH. `debian/copyright`
lleva una estrofa `Files: vendor/*` con las licencias que lista `lock` (§3).

## 3. `debfactory lock lazysql`

Al terminar, además del diff de siempre:

```text
toolchain go 1.27.5: amd64 <sha256> (firma gpg EB4C…F2E7 ok), arm64 <sha256> (firma gpg ok)
módulos de go: 66 verificados contra go.sum (vendor <sha256>)
licencias de los módulos:
  MIT: github.com/gdamore/tcell/v2, github.com/rivo/tview, …
  BSD-3-Clause: golang.org/x/sys, golang.org/x/text, …
  Apache-2.0: …
```

Fallos (la versión no se bloquea en silencio: el comando sale con error y el mensaje nombra el
dato):

| Caso | Mensaje |
|------|---------|
| Go más nuevo que el declarado | `go.mod de lazysql <versión> pide Go <x>; el manifiesto declara <y> (sube toolchain.version y ejecuta lock)` |
| Hash distinto | `módulo <ruta>@<versión>: go.sum dice <h1>, el archivo da <h1>` |
| Módulo sin línea en go.sum | `módulo <ruta>@<versión>: no está en go.sum` |
| Sin módulos externos | `<p> <v>: no hay módulos externos que vendorizar; quita deps del manifiesto` |
| go.sum incompleto | `go.sum cambió al vendorizar: upstream no lo tiene completo` |
| Módulo con licencia no reconocida en el vendor/ de upstream (sin archivo: solo aviso, specs/017) | `licencias del vendor/ que trae el fuente: <dir>/vendor/<ruta>: sin licencia reconocida` |
| Licencia | Los mensajes del gate de la fase 009, con la ruta del módulo como dependencia |

## 4. Compilación

- El contenedor de compilación tiene en el PATH `/opt/toolchain/bin` y `/opt/toolchain`, y en el
  entorno `GOTOOLCHAIN=local`, `GOPROXY=off` y `GOWORK=off`, además de lo de hoy. La red se corta antes de
  `dpkg-buildpackage`, como en todo nivel 2.
- Un módulo que falta en `vendor/` hace fallar `go build`, porque `-mod=vendor` no descarga
  nada; la versión no se publica (FR-006).
- El paquete fuente contiene `lazysql_0.7.0.orig.tar.gz`, `lazysql_0.7.0.orig-vendor.tar.xz` y
  `lazysql_0.7.0-1.debian.tar.xz`. El estado del repositorio registra el componente `vendor` con
  su sha256, y la PC lo compara con `vendor_sha256` antes de firmar.

## 5. `debian/upstream/toolchain`

```text
name: go
version: 1.27.5
gpg_fingerprint: EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796
gpg_key: debian/upstream/toolchain-key.asc
amd64: {url: https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz, sha256: <sha256>, asc: https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz.asc}
arm64: {url: https://dl.google.com/go/go1.27.5.linux-arm64.tar.gz, sha256: <sha256>, asc: https://dl.google.com/go/go1.27.5.linux-arm64.tar.gz.asc}
```

Con minisign se mantiene el formato de hoy (`minisign_key` y `minisig`). Las claves que no se
usan no aparecen.

## 6. Guía de recompilación (paso `debfactory:toolchain`)

El paso existente se amplía, sin cambiar lo que hace con Zig:

1. Lee `url` y `sha256` de la arquitectura, baja el archivo y comprueba el sha256.
2. Si hay `minisign_key`, verifica la firma `.minisig`. Si hay `gpg_fingerprint` (requiere los
   paquetes `gpg` y `gpgv` de la distribución):
   1. Arma un llavero con `gpg --dearmor` desde `gpg_key`.
   2. Verifica el `.asc` con `gpgv --status-fd 1`.
   3. Exige que el fingerprint de `VALIDSIG` sea el declarado.
3. Desempaca con `tar -xf`, que detecta solo gz o xz, en `/opt/toolchain`.
4. Enlaza en `/usr/local/bin` los ejecutables de `/opt/toolchain/*` y `/opt/toolchain/bin/*`.

El paso de compilación exporta `GOTOOLCHAIN=local` y `GOPROXY=off` (inocuos si el paquete no es
de Go) y corta la red como hoy.

## 7. Procedencia publicada

`supply.deps` gana `manager`:

```json
{"toolchain": {"name": "go", "version": "1.27.5", "ok": true},
 "deps": {"manager": "go", "count": 66, "skipped": 0, "ok": true}}
```
