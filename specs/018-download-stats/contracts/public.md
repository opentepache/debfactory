# Contrato: totales públicos (segunda entrega)

`<data>/stats/public.json` es la única fuente de cifras de descargas del sitio, y todo su contenido
puede publicarse.

```json
{
  "schema": 1,
  "since": "2026-11-27",
  "through": "2026-12-26",
  "total": 18342,
  "packages": {"hugo": 2210, "zellij": 1874}
}
```

- `packages` solo contiene paquetes con 100 descargas o más (FR-018).
- No hay ningún otro campo: ni días, versiones, arquitecturas, «otros» ni «desconocidas» (FR-019).
  Que un paquete falte no se explica en el archivo ni en la página.
- Si ningún día está filtrado, el archivo no se escribe y el sitio no muestra nada (FR-009).

## `opentepache-site`

- Portada: total del repositorio y `since`. Página de un paquete publicado: su total, si está.
- El texto dice «descargas», nunca «usuarios», y enlaza a la explicación de qué se cuenta (FR-022).
- Archivo ausente, ilegible o de otro `schema`: el sitio se genera sin totales y lo escribe en el
  log. Nunca falla por esto (SC-008).
- Un cambio en el archivo cuenta como cambio del sitio, aunque el serial sea el mismo.
