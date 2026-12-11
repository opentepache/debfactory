# Fixtures de módulos de Go (specs/013)

- `cache/download/`: caché con la disposición de `GOMODCACHE` (zips, `.mod`, `.info`, `list`).
  Sirve también de `GOPROXY=file://…`.
- `src/`: fuente de un programa con un módulo normal, una ruta con mayúsculas, un reemplazo local
  (`./local`), un reemplazo hacia otro módulo (`example.com/old => example.com/new v1.1.0`) y un
  requerimiento sin paquetes (`example.com/unused`, solo con su línea `/go.mod`).
- `vendor/`: lo que daría `go mod vendor` para `src/`.

Los hashes `h1:` de `src/go.sum` los calculó el Go real, no `internal/gomod`. Para regenerarlos
después de cambiar un zip, ejecuta en un módulo vacío:

```sh
GOTOOLCHAIN=local GOPROXY=file://$PWD/testdata/gomod/cache/download GOSUMDB=off \
  GOFLAGS=-mod=mod GOMODCACHE=$(mktemp -d) go mod download -json example.com/a@v1.0.0
```

y copia `Sum` y `GoModSum` a `src/go.sum`.
