# Data Model: Nivel 2 para programas en Go

Solo lo que cambia o se agrega. Lo demás (manifiesto, lockfile, estado del repositorio) sigue
como en las fases 008 y 009.

## Manifiesto (`internal/manifest`, `schema/manifest.v1.schema.json`)

| Campo | Cambio | Regla |
|-------|--------|-------|
| `deps.manager` | enum `zig` \| `go` | Requiere `toolchain` (regla nueva para los dos gestores; hoy `deps` sin toolchain se ignora en silencio). Con `go`, `toolchain.name` MUST ser `go` |
| `deps.skip` | patrón de clave ampliado a `^[A-Za-z0-9_.@~/+-]+$` | Con `manager: go` MUST estar vacío (D9) |
| `deps.exclude_paths` | sin cambio | Con `manager: go` MUST estar vacío (D9) |
| `license_exceptions[].dependency` | patrón ampliado a `^[A-Za-z0-9_.@~/+-]+$` | Con `go`, ruta de módulo; MUST corresponder a un módulo resuelto (regla de la fase 009) |
| `toolchain.*` | sin cambio | El toolchain de Go usa `signing.gpg` (D1) |

## Lockfile (`internal/lock`)

```yaml
toolchain: {amd64: <sha256>, arm64: <sha256>}
signatures:
  https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz.asc: <sha256>
  https://dl.google.com/go/go1.27.5.linux-arm64.tar.gz.asc: <sha256>
deps:
  - name: github.com/gdamore/tcell/v2
    version: v2.13.8
    url: https://proxy.golang.org/github.com/gdamore/tcell/v2/@v/v2.13.8.zip
    hash: h1:…            # el de go.sum
    sha256: <sha256 del .zip>
  - name: example.com/local
    version: ""           # reemplazo local: sin url ni hash
vendor_sha256: <sha256 de lazysql_0.7.0.orig-vendor.tar.xz>
```

| Campo | Tipo | Regla |
|-------|------|-------|
| `Entry.VendorSHA256` (`vendor_sha256`) | hex64 | Nuevo. Excluyente con `zigdeps_sha256` (lo comprueba `wellFormed`). Que corresponda a `deps.manager` lo comprueba el build (D5) |
| `Dep.Version` (`version`) | string | Nuevo, omitempty. Go: versión del módulo; Zig: vacío |
| `Dep.URL` | string | Requerido salvo en un reemplazo local de Go; con un reemplazo hacia otro módulo, la URL del reemplazo (D3 punto 5) |
| `Dep.Hash` | string | Go: `h1:` + base64 de 32 bytes; requerido salvo en reemplazo local |
| `Dep.SHA256` | hex64 | Go: sha256 del `.zip` del módulo; requerido salvo en reemplazo local |
| Orden de `deps` | — | Por `Hash` estrictamente creciente (como hoy); los reemplazos locales al final, por `Name` |
| `Entry.Components()` | método | `{"zigdeps": ZigdepsSHA256}` o `{"vendor": VendorSHA256}` o vacío. Lo usan lock, build, hospedado, repo y aceptación de la PC (D5) |

`Equal` compara también `VendorSHA256`. `lockcmd.diff` informa `vendor_sha256` y los módulos
agregados, quitados o con versión cambiada.

## Gestor de dependencias (`internal/build`)

| Implementación | `Component()` | `DepDir(out, d)` | `BuildEnv()` |
|----------------|---------------|------------------|--------------|
| `zigManager` | `zigdeps` | `<out>/<d.Hash>` | — |
| `goManager` | `vendor` | `<out>/vendor/<d.Name>` | `GOTOOLCHAIN=local`, `GOPROXY=off` |

`Resolve` devuelve el árbol del componente (`out`) y la lista de dependencias ordenada. Con
`want` no vacío (build), la lista MUST ser igual a `want` y el sha256 del componente igual al del
lockfile; si no, la versión falla.

## Módulos de Go (`internal/gomod`, nuevo, puro)

| Tipo / función | Qué es |
|----------------|--------|
| `GoVersion(gomod []byte) (string, error)` | La línea `go` de `go.mod`; si falta, `1.16` (regla de Go) |
| `CompareGo(a, b string) int` | Orden de versiones de Go: `1.27` < `1.27rc1` < `1.27.0` < `1.27.1` |
| `Sum` / `ParseSum(data []byte)` | Mapa `ruta@versión` → `h1:` (ignora las líneas `/go.mod`) |
| `Module{Path, Version, Replace}` / `ParseModulesTxt(data []byte)` | Módulos de `vendor/modules.txt` (líneas `# ruta versión [=> reemplazo]`); los reemplazos locales tienen `Replace` con ruta relativa |
| `EscapePath(p string) string` | Mayúsculas como `!x` (rutas de la caché y del proxy) |
| `HashZip(path string) (string, error)` | `h1:` de un zip de módulo (algoritmo `dirhash.Hash1`) |

## Informe de cadena de suministro (`internal/supply/report.go`)

| Campo | Cambio |
|-------|--------|
| `DepsReport.Manager` | Nuevo, `zig` \| `go`, omitempty |

## `debian/upstream/toolchain` (paquete fuente)

Hoy solo expresa minisign. Se amplía para GPG (contrato completo en
[contracts/level2-go.md](contracts/level2-go.md)):

```text
name: go
version: 1.27.5
gpg_fingerprint: EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796
gpg_key: debian/upstream/toolchain-key.asc
amd64: {url: https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz, sha256: …, asc: https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz.asc}
arm64: {url: …, sha256: …, asc: …}
```

`srcpkg.Prepare` copia la llave de `key_file` a `debian/upstream/toolchain-key.asc`.

## Estado del repositorio

Sin cambios de formato: `Orig.Components` ya es un mapa (`internal/repo/state.go:63-83`) y
admite `vendor` igual que `zigdeps`.
