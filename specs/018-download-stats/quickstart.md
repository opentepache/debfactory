# Quickstart: validar las estadísticas de descargas

## Requisitos

- Token de Cloudflare con «Zone Analytics: Read», solo en la zona `opentepache.org`, guardado en un
  archivo con modo 600.
- `config.yaml` según [data-model.md § 1](data-model.md).

## 1. Qué permite la zona (antes de escribir el resto)

```sh
debfactory stats check --config config.yaml --token-file <archivo>
```

Esperado: conjunto disponible, días que conserva, duración máxima de una consulta y
`separar APT: sí`. Con `no`, la segunda entrega queda bloqueada (FR-009).

Comprobación de los clientes: instalar un paquete con `apt` desde el repositorio público, esperar
unos minutos y ver que la descarga aparece como APT; repetir con `curl` y ver que cuenta como «otros».

## 2. Pruebas automáticas

```sh
go test ./internal/stats/ ./cmd/debfactory/ ./internal/ci/
```

Cubren: recoger, repetir sin duplicar, 5 días de pausa, pausa más larga que la conservación, fallo a
mitad, respuesta truncada, sin `userAgent`, muestreo, ruta desconocida, versión purgada, token fuera
de la salida y aviso de atraso.

## 3. Recogida real en un directorio desechable

```sh
d=$(mktemp -d)
debfactory stats collect --config config.yaml --token-file <archivo> --data "$d"
debfactory stats collect --config config.yaml --token-file <archivo> --data "$d"
debfactory stats report --data "$d"
```

Esperado: la primera recoge los días que conserva el hosting; la segunda dice `0 días recogidos` y no
cambia ningún archivo. El total de un día coincide con el panel de Cloudflare para los mismos
filtros. Necesita una copia de `audit.jsonl` en `$d/ci/`.

## 4. Revisión de privacidad (SC-006)

Leer un archivo de `days/` y `public.json`: solo fechas, paquetes, versiones, arquitecturas y números.

## 5. En la PC

```sh
sudo systemctl enable --now debfactory-stats.timer
sudo systemctl start debfactory-stats.service
journalctl -u debfactory-stats.service -n 20
just stats
```

## 6. Fallo sin efecto en la publicación (SC-008)

Con un token no válido, `collect` termina con 1 y no cambia nada; `ci main` publica igual.
