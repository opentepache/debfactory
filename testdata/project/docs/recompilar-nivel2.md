# Recompilar un paquete de nivel 2

Los paquetes de nivel 2 se compilan desde el código fuente, uno por cada suite. Junto a cada
binario el repositorio publica su paquete fuente (`.dsc`, `.orig.tar.*`, `.debian.tar.xz`) y el
`.buildinfo` con el entorno exacto de la compilación. Con esta guía obtienes el mismo `.deb`, byte
a byte, a partir de ese código fuente.

Se necesita un sistema limpio de la misma suite y arquitectura que el binario (un contenedor sirve:
`docker run --rm -it debian:trixie`) con el repositorio agregado como en la
[guía de usuario](usuario.md). Los ejemplos usan `tepache-hello`; cambia el nombre por el del paquete.

## 1. Activar el código fuente del repositorio

```sh debfactory:srcadd
sudo sed -i 's/^Types: deb$/Types: deb deb-src/' /etc/apt/sources.list.d/debfactory.sources
sudo apt-get update
sudo apt-get install -y dpkg-dev
```

## 2. Bajar el código fuente

En la misma ruta que usaron las compilaciones publicadas (la de los buildd de Debian):

```sh debfactory:source
sudo mkdir -p /build/reproducible-path
sudo chown "$(id -u):$(id -g)" /build/reproducible-path
cd /build/reproducible-path
apt-get source tepache-hello
```

`apt-get source` comprueba el `.dsc` y sus archivos contra los índices firmados del repositorio.

## 3. Instalar las dependencias de compilación

```sh debfactory:builddeps
cd /build/reproducible-path
sudo apt-get build-dep -y ./tepache-hello-*/
```

Para una versión publicada hace tiempo, las dependencias de tu suite pueden haber cambiado de
versión. El `.buildinfo` publicado junto al `.deb` (en el mismo directorio de `pool/`) lista las
versiones exactas (`Installed-Build-Depends`); instálalas desde el archivo histórico de la
distribución (`snapshot.debian.org` para Debian) antes de compilar.

## 3b. Toolchain de upstream (solo si el paquete lo usa)

Algunos paquetes se compilan con el toolchain oficial de su proyecto (por ejemplo, Zig para
ghostty), que no está en la distribución. El paquete fuente lo declara en
`debian/upstream/toolchain`: URL y sha256 por arquitectura y, si el proyecto firma con minisign,
su llave y la firma. Si el archivo no existe, este paso no hace nada.

```sh debfactory:toolchain
cd /build/reproducible-path/tepache-hello-*/
if [ -f debian/upstream/toolchain ]; then
  sudo apt-get install -y curl minisign xz-utils gpg gpgv
  arch=$(dpkg --print-architecture)
  line=$(grep "^$arch: " debian/upstream/toolchain)
  url=$(echo "$line" | sed -n 's/.*url: \([^,}]*\).*/\1/p')
  sha=$(echo "$line" | sed -n 's/.*sha256: \([0-9a-f]*\).*/\1/p')
  curl -fsSLo /tmp/toolchain.tar "$url"
  echo "$sha  /tmp/toolchain.tar" | sha256sum -c -
  key=$(sed -n 's/^minisign_key: //p' debian/upstream/toolchain)
  if [ -n "$key" ]; then
    sig=$(echo "$line" | sed -n 's/.*minisig: \([^,}]*\).*/\1/p')
    curl -fsSLo /tmp/toolchain.tar.minisig "$sig"
    minisign -Vm /tmp/toolchain.tar -x /tmp/toolchain.tar.minisig -P "$key"
  fi
  fpr=$(sed -n 's/^gpg_fingerprint: //p' debian/upstream/toolchain)
  if [ -n "$fpr" ]; then
    asc=$(echo "$line" | sed -n 's/.*asc: \([^,}]*\).*/\1/p')
    curl -fsSLo /tmp/toolchain.tar.asc "$asc"
    gpg --dearmor < "$(sed -n 's/^gpg_key: //p' debian/upstream/toolchain)" > /tmp/toolchain.gpg
    gpgv --status-fd 1 --keyring /tmp/toolchain.gpg /tmp/toolchain.tar.asc /tmp/toolchain.tar > /tmp/toolchain.status
    awk -v f="$fpr" '$2 == "VALIDSIG" && ($3 == f || $12 == f) { ok = 1 } END { exit !ok }' /tmp/toolchain.status
    echo "firma gpg de $fpr verificada"
  fi
  sudo mkdir -p /opt/toolchain
  sudo tar -xf /tmp/toolchain.tar -C /opt/toolchain --strip-components=1
  for f in /opt/toolchain/* /opt/toolchain/bin/*; do
    [ -f "$f" ] && [ -x "$f" ] || continue
    sudo ln -sf "$f" /usr/local/bin/
  done
fi
```

Si upstream firma el toolchain con GPG (Go), la llave viaja en el paquete fuente
(`debian/upstream/toolchain-key.asc`) y el paso exige que la firma sea de la llave cuyo
fingerprint declara `debian/upstream/toolchain`.

## 4. Compilar

```sh debfactory:rebuild
cd /build/reproducible-path/tepache-hello-*/
export SOURCE_DATE_EPOCH=$(dpkg-parsechangelog -STimestamp) DPKG_DEB_COMPRESSOR_TYPE=xz
export GOTOOLCHAIN=local GOPROXY=off
dpkg-buildpackage -b -us -uc
```

`GOTOOLCHAIN=local` y `GOPROXY=off` impiden que Go baje otro toolchain o módulos: los paquetes
en Go compilan con el toolchain de arriba y su componente `vendor/` (en los demás no hacen nada).
`DPKG_DEB_COMPRESSOR_TYPE=xz` hace falta en Ubuntu, cuyo `dpkg` comprime con zstd por defecto: los
paquetes publicados usan xz en todas las suites.

## 5. Comparar con el paquete publicado

```sh debfactory:compare
mkdir -p /tmp/publicado && cd /tmp/publicado
apt-get download tepache-hello
cmp /tmp/publicado/tepache-hello_*.deb /build/reproducible-path/tepache-hello_*.deb && echo "idéntico al publicado"
```

`cmp` no imprime nada y la última línea dice `idéntico al publicado` si los dos `.deb` son iguales
byte a byte.
