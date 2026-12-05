# Verificar un paquete

*Español · [English](verify.md)*

Cómo comprobar por tu cuenta, sin credenciales, que un paquete de `https://apt.opentepache.org`
es el que dice su página de procedencia y que sale del código o del binario declarado.

## Qué se puede demostrar

Cada versión publicada tiene una página de procedencia,
`https://apt.opentepache.org/packages/<paquete>/<versión>/`, y su `provenance.json`. Ahí está el
commit del repositorio [`opentepache/packages`](https://github.com/opentepache/packages) con el
manifiesto y el lockfile que la produjeron (`manifest_commit`), la ejecución de GitHub Actions
que la compiló, las atestaciones de cada `.deb` y las pruebas de instalación.

La cadena que se puede comprobar es:

1. **Índice firmado.** `InRelease` está firmado con la llave del repositorio, cuya llave maestra
   tiene el fingerprint publicado en la portada.
2. **El `.deb` es el registrado.** Su sha256 coincide en `Packages` (cubierto por la firma) y en
   `provenance.json`.
3. **Se compiló en GitHub Actions.** Si el `.deb` se compiló allí, tiene una atestación de
   Sigstore que lo liga a la ejecución de `opentepache/packages`.
4. **Se reconstruye igual.** Desde `manifest_commit`, con la misma herramienta, en contenedores,
   el paquete vuelve a dar el mismo sha256.

Lo que demuestra el paso 4 depende del nivel del paquete (`level` en `provenance.json`):

- **Nivel 1** (casi todos): el `.deb` reempaqueta el binario oficial de upstream. La
  reconstrucción demuestra que sale exactamente de ese binario y ese manifiesto. El binario se
  verificó al fijar el lockfile, contra lo que upstream publique: sus checksums, su firma con
  una llave fijada en el manifiesto o su atestación SLSA. Que el binario de upstream corresponda
  a su código fuente es responsabilidad de upstream, y solo se puede comprobar si publica
  atestaciones (ver [más abajo](#procedencia-de-upstream)).
- **Nivel 2** (se compila desde el código fuente, p. ej. ghostty): antes de compilar, el tarball
  del código se compara con el tag de git de upstream; cada `.deb` se compila dos veces en
  entornos distintos y solo se publica si salen iguales. La reconstrucción vuelve a compilarlo
  desde el código y compara el sha256: es la prueba de que salió del código declarado.

Ninguna comprobación dice que el software de upstream sea de fiar: aseguran que lo que instalas
es exactamente lo que publicó upstream y que nadie lo alteró por el camino.

## Requisitos

Linux (Debian o Ubuntu) con:

- Go 1.26 o posterior y `git`, para compilar la herramienta.
- `gpg`, `gpgv` y `xz-utils` (`sudo apt-get install -y gnupg gpgv xz-utils`).
- Docker: la atestación se comprueba con cosign en un contenedor, y la reconstrucción corre en
  contenedores.
- Para reconstruir un paquete arm64 en una máquina amd64, `qemu-user-binfmt`.

## Obtener la herramienta en la versión correcta

La reconstrucción solo da el mismo sha256 con la versión de debfactory que se usó al publicar. El
repositorio de paquetes la fija en `debfactory.version`, así que basta con leerla en
`manifest_commit`:

```sh
pkg=atuin ver=18.25.1-0~tepache1
commit=$(curl -fsS "https://apt.opentepache.org/packages/$pkg/$ver/provenance.json" |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["manifest_commit"])')
tool=$(curl -fsS "https://raw.githubusercontent.com/opentepache/packages/$commit/debfactory.version")

git clone https://github.com/opentepache/debfactory.git
cd debfactory && git checkout "$tool"
go build -o debfactory ./cmd/debfactory
```

La versión Debian (`18.25.1-0~tepache1`) aparece en la página del paquete y en
`apt-cache policy <paquete>`.

En vez de compilarla, puedes bajar el binario que publicó GitHub para ese commit (desde que existe
el workflow `tool.yml`; las versiones anteriores solo se compilan) y verificar su atestación:

```sh
gh release download "tool-$tool" --repo opentepache/debfactory --pattern debfactory-linux-amd64
gh attestation verify debfactory-linux-amd64 --repo opentepache/debfactory \
  --signer-workflow opentepache/debfactory/.github/workflows/tool.yml \
  --source-digest "$tool" --source-ref refs/heads/main --deny-self-hosted-runners
install -m 755 debfactory-linux-amd64 debfactory
```

Para no depender de GitHub, compílalo tú con la misma receta y compara: el resultado es idéntico
byte a byte.

```sh
GOTOOLCHAIN=go$(sed -n 's/^go //p' go.mod) CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-X debfactory/internal/version.Commit=$tool" -o repro ./cmd/debfactory
cmp repro debfactory-linux-amd64 && echo idéntico
```

## Ejecutar la verificación

```sh
./debfactory verify atuin 18.25.1-0~tepache1 --suite trixie --arch amd64
```

Recorre los cuatro pasos y termina con `verificado` o con `no verificado` y el motivo; un error
del entorno (red, Docker) no es un resultado. Opciones:

| Opción | Uso |
|---|---|
| `--suite S` | Suite del índice que se comprueba (por defecto, la primera probada). |
| `--arch A` | `amd64` (por defecto) o `arm64`. |
| `--no-rebuild` | Omite la reconstrucción (paso 4): solo firma, sha256 y atestación. |
| `--keyring F` | Usa tu keyring en lugar del publicado. Sin él, el publicado se comprueba contra las huellas del sitio. |
| `--site URL` | Otro espejo del repositorio. |

## Comprobaciones manuales

Sin la herramienta también se puede comprobar casi todo:

- **La llave.** `gpg --show-keys --with-fingerprint /etc/apt/keyrings/debfactory.gpg`: el
  fingerprint de la llave maestra (`pub`) debe coincidir con el de la portada. Con la llave
  correcta, apt ya rechaza cualquier índice o `.deb` alterado.
- **El `.deb`.** `apt-get download <paquete>` y `sha256sum` del archivo: debe coincidir con el
  sha256 de la página de procedencia.
- **La atestación.** Con un `gh` que tenga `gh attestation` (2.49 o posterior):
  `gh attestation verify <archivo>.deb --repo opentepache/packages`. El enlace de Sigstore de la
  página de procedencia lleva a la misma entrada del registro de transparencia.
- **El manifiesto y el lockfile.** En `opentepache/packages`, en `manifest_commit`,
  `packages/<paquete>/` tiene de dónde se descarga el binario o el código, su sha256 fijado y la
  firma o llave de upstream que se exigió.

## Procedencia de upstream

Para el nivel 1, lo último de la cadena es el binario de upstream. Si upstream publica
atestaciones de GitHub, puedes comprobarlas sobre el archivo cuyo sha256 fija el lockfile, por
ejemplo:

```sh
gh attestation verify atuin-x86_64-unknown-linux-musl.tar.gz --repo atuinsh/atuin
```

Si el release de upstream es inmutable, GitHub firma además una atestación de release que liga cada
archivo al repositorio y al tag. La herramienta la verifica igual que la SLSA (con la raíz de
confianza de GitHub) y la página de procedencia dice qué tipos se verificaron. Para comprobarla tú:

```sh
gh release verify-asset v3.15.0 shfmt_v3.15.0_linux_amd64 --repo mvdan/sh
```

Si upstream solo publica checksums o firma sus versiones, eso es lo que el lockfile dejó
verificado; no hay forma de ligar su binario a su código fuente sin compilarlo, que es lo que
hace el nivel 2.
