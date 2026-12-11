# Quickstart: validar el nivel 2 en Go

## Prerrequisitos

- Docker en el host y Go 1.26 para la herramienta (`GOTOOLCHAIN=local`).
- Red solo para los pasos e2e y para `lock` real; las pruebas unitarias y de integración no la
  usan.

## 1. Pruebas rápidas (sin red)

```sh
go test ./internal/gomod/ ./internal/lock/ ./internal/manifest/ ./internal/supply/ ./internal/build/
```

Esperado:
- `internal/gomod`: `h1:` de los zips de `testdata/gomod/` igual al de su `go.sum`, orden de
  versiones de Go y lectura de `modules.txt` con reemplazos.
- `internal/supply`: el resolvedor falso de Go cubre el hash distinto, el módulo fuera de
  `go.sum`, el reemplazo local y el vendor reproducible (dos corridas, mismo sha256).
- `internal/build`: lock y build con `manager: go` producen `vendor_sha256` y el componente
  `vendor`, y fallan con una excepción de licencia que no corresponde a ningún módulo.
- `internal/manifest` y `internal/lock`: las reglas del data-model (go sin toolchain, `skip` con
  go, `vendor_sha256` junto a `zigdeps_sha256`).

## 2. Integración

```sh
go test -tags integration ./internal/repo/ ./internal/ci/
just check
```

Esperado:
- Se publica un paquete con `.orig-vendor.tar.xz`.
- La aceptación de la PC rechaza un componente `vendor` con otro sha256.
- ghostty sigue usando `zigdeps`.

## 3. e2e con el fixture en Go (red, ≤ 15 min)

```sh
just e2e
```

Además de lo de hoy, incluye `TestE2ELevel2Go` con `testdata/fixtures/level2-go/`
(tepache-hello-go con `github.com/google/shlex`, en trixie/amd64):

1. `lock` registra el toolchain de Go con su firma GPG, un módulo y `vendor_sha256`.
2. La doble compilación da dos `.deb` idénticos.
3. Siguiendo `testdata/project/docs/recompilar-nivel2.md` desde el `.dsc` publicado, con
   toolchain verificado por `.asc` y sin red, sale un `.deb` con el mismo sha256 (SC-004).
4. El `.dsc` pasa lintian y el `.deb` se instala y responde a su prueba.

## 4. Compatibilidad (SC-006)

```sh
go test -tags e2e -run 'TestE2ERebuildToolchain|TestE2EGhosttyLocal' ./internal/repotest/
```

Esperado: el fixture de Zig y ghostty dan el mismo lockfile y el mismo sha256 que antes del
cambio.

## 5. En `packages`, tras integrar (lazysql)

1. PR que sube `debfactory.version`.
2. PR de lazysql:
   - `packages/lazysql/lazysql.yaml` como en [contracts/level2-go.md](contracts/level2-go.md) §1.
   - `google-linux-signing-key.asc`.
   - `debian/` con la plantilla §2.
   - `debfactory lock lazysql` y las excepciones de licencia que pida el gate.
3. Esperado en el PR:
   - Doble compilación idéntica en todas las suites para amd64 y arm64 (SC-001).
   - Gate de licencias en verde para los 66 módulos (SC-003).
4. Tras publicar (SC-002):
   - `strings /usr/bin/lazysql | grep -i telemetry` no muestra ninguna URL de colector.
   - Abrir `lazysql` no muestra el aviso de telemetría.
