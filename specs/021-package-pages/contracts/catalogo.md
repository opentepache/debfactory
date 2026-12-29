# Contrato: textos del catálogo

Un archivo por paquete en `site`: `catalog/<paquete>.yaml`. Todos los campos son obligatorios.

```yaml
checked: "0.69.0"            # versión de upstream con la que se comprobó
related: [jjui, gh-dash, difftastic]
en:
  about: "…"
  features: ["…", "…"]
es:
  summary: "interfaz de terminal sencilla para git"
  about: "…"
  features: ["…", "…"]
```

## Reglas

- **`summary`** (es): hasta 80 caracteres, en minúscula, sin punto final y sin el nombre del paquete.
  Es la frase tras "lazygit 0.69.0 ·".
- **`about`**: de 150 a 420 caracteres. Qué es, para qué sirve y a quién. Empieza por el nombre. Si
  la orden se llama distinto que el paquete, o necesita algo para funcionar (una cuenta, Docker, una
  línea en la configuración de la shell), lo dice.
- **`features`**: de cuatro a seis, de 25 a 110 caracteres, sin punto final. Cada una es algo
  concreto que el usuario puede hacer, y empieza por un verbo: infinitivo en español ("Preparar
  líneas sueltas"), forma base en inglés ("Stage individual lines"). Continúan la frase "Con X
  puedes:" / "With X you can:".
- **`related`**: de tres a cinco paquetes del catálogo, por uso: el que se usa con él o en su lugar.
- Los dos idiomas dicen lo mismo y con el mismo número de funciones, pero no palabra por palabra.

## Tono

Español neutro, con "tú". Frases cortas, sin publicidad ("potente", "increíble", "blazing fast"),
sin cifras de rendimiento, sin comparar con otros repositorios ni nombrarlos. Texto plano: sin
Markdown ni HTML. "Orden" y no "comando"; los nombres de opciones y archivos, tal cual.

## Comprobación

Cada función se comprueba en el paquete publicado (`--help`, manual o ejecutándola) o en la
documentación oficial de esa versión. Lo que no se puede comprobar no se escribe. Revisa un agente
distinto del que redactó.
