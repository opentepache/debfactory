# Quickstart: validar la fase 011

Escenarios para comprobar la fase de punta a punta. Los formatos y las órdenes están en
[contracts/](contracts/) y [data-model.md](data-model.md).

## Requisitos previos

- La PC de publicación con `<data>` en `/srv/debfactory/data`, el usuario `dfpub`, y `gh` con
  sesión iniciada para bajar releases.
- debfactory en el **release A** (research D8 paso 2) instalado y fijado en `packages`.
- Un release `v1.0.0` de `opentepache/site` con su atestación.
- La configuración de rclone de `dfpub` con el destino `r2`, la misma de hoy (contracts/hosting.md).

## 1. Paridad antes de migrar (SC-004)

En el repositorio del sitio:

```sh
go test ./... -run TestParity
```

**Esperado**: con el mismo `testdata/site/site.json`, el árbol de `opentepache-site preview` y el de
`debfactory site build` (en el commit fijado por la prueba) son iguales, salvo la meta `generator`
y el pie.

## 2. Instalación verificada (historia 2, FR-017)

```sh
just site-install 1.0.0
readlink /srv/debfactory/site/current      # releases/1.0.0
/srv/debfactory/site/current/opentepache-site version   # 1.0.0
```

**Esperado**: la orden dice que la atestación verificó.

**Negativo**: con un binario alterado (por ejemplo, `--pattern` apuntando a un archivo local
cambiado), la verificación falla y `current` no cambia.

## 3. Regenerar a mano, sin CI (historia 1, SC-002)

Como `dfpub`, con los workflows de `packages` deshabilitados:

```sh
debfactory site export --root ~/packages --data /srv/debfactory/data
opentepache-site publish --dry-run
opentepache-site publish
```

**Esperado**:
- `--dry-run` lista lo que subiría y no escribe nada.
- `publish` termina con `site: serial N, …; r2: subidas S, borradas B (opentepache-site
  1.0.0)`.
- Repetir `publish` da `sin cambios … nada que subir`.

## 4. Bloqueo compartido (FR-008)

Durante una publicación (`ci main` en curso), ejecutar `opentepache-site publish`.

**Esperado**: código 3 y "hay una operación en curso"; nada subido.

## 5. Archivo atrasado y schema desconocido (casos límite)

- Cambiar a mano el `serial` de una copia de `site.json` y ejecutar
  `publish --config <config con data de prueba>`. **Esperado**: código 4, nombra los dos seriales
  y no sube nada.
- Poner `schema: 99`. **Esperado**: código 5, `schema 99 no soportado`.

## 6. Rutas del repositorio, archivos protegidos y entorno mínimo (FR-016, FR-016a, FR-016c)

```sh
env -i PATH=/usr/bin HOME=/home/dfpub opentepache-site publish --dry-run   # funciona sin otras variables
```

- **Ruta reservada en el árbol**: con un `site.json` de prueba que tenga un paquete llamado
  `dists`, ejecutar `preview`. **Esperado**: falla porque la ruta es reservada.
- **Ruta reservada en el registro**: con una copia del registro de subida que tenga
  `dists/trixie/InRelease` en `previous_files`, ejecutar `publish --dry-run` contra un destino de
  prueba. **Esperado**: código 1 y nada que borrar.
- **Archivo nuevo de la raíz**: con un `gen-N.json` de prueba que liste `otro.gpg` en `files`, y
  `otro.gpg` en `previous_files` del registro. **Esperado**: código 1, sin cambiar la aplicación.
- **Archivos protegidos** (FR-016c): con una copia del registro que tenga `robots.txt` y
  `BingSiteAuth.xml` en `previous_files`, y un árbol sin ellos, ejecutar `publish --dry-run`.
  **Esperado**: no aparecen entre los borrados, y el log avisa que se descartaron.
- Después de un `publish` real, `curl -sI` a los cinco archivos protegidos devuelve 200.

## 7. Sin cambios para apt ni en las URLs (FR-016b)

Después del primer `publish` de la aplicación:

```sh
curl -s -o /dev/null -w '%{http_code}\n' https://apt.opentepache.org/            # 200
curl -s https://apt.opentepache.org/ | grep -o 'opentepache-site [0-9.]*'         # versión de la aplicación
curl -s -o /dev/null -w '%{http_code}\n' https://apt.opentepache.org/debfactory.gpg   # 200
```

En un contenedor Debian limpio, `apt update` con el repositorio configurado funciona igual que
antes. `debfactory repo verify` contra `r2` pasa. `just ci-doctor` muestra ✅ en el sitio.

## 8. Integración en el flujo (historia 3, SC-003, FR-010)

1. Poner `site.app` en `config/debfactory.yaml` de `packages` (PR).
2. Publicar una versión de un paquete.
   **Esperado**: 1–2 minutos después de terminar el workflow, su página está en línea. El log
   termina con la línea de resumen de `opentepache-site`.
3. Renombrar temporalmente `current` y publicar.
   **Esperado**: el paquete queda publicado, se abre el issue `site`, y la siguiente ejecución
   del flujo con `current` restaurado lo cierra.

## 9. Cambio del sitio sin tocar debfactory ni packages (SC-001)

1. Cambiar un texto en `i18n/es.yaml` del repositorio del sitio y sacar `v1.0.1`.
2. `just site-install`, y después `opentepache-site publish`.

**Esperado**: el texto cambia en línea en menos de 5 minutos, y `git log` de debfactory y de
`packages` no tiene commits nuevos.

## 10. Temporizador (historia 4)

```sh
systemctl list-timers opentepache-site.timer
```

Con el sitio atrasado a propósito (por ejemplo, tras un `publish` fallido), esperar el disparo o
ejecutar `systemctl start opentepache-site.service`. **Esperado**: el sitio queda al día; con una
publicación en curso, el servicio termina bien (código 3 aceptado).
