# Contrato: formato y guía de estilo de los tutoriales

## 1. Archivos

`tutorials/<id>/en.md` y `tutorials/<id>/es.md` en el repositorio `site`. El `<id>` usa minúsculas,
números y guiones: el nombre del paquete si cubre uno (`yq`), o la tarea si cubre varios
(`find-files`).

```yaml
---
title: Lee y modifica archivos YAML con yq   # ≤ 60 caracteres
description: Consulta, cambia y convierte YAML desde la terminal, con ejemplos que puedes copiar.  # 70–155
packages: [yq]
tested: {yq: 4.55.1}          # versión de upstream de cada paquete de packages
updated: 2026-12-28
---
```

Todos los campos son obligatorios y no se admiten otros. `packages`, `tested` y `updated` son
iguales en los dos idiomas.

## 2. Estructura

1. **Entrada**, sin título: uno o dos párrafos con lo que el lector va a conseguir y para quién es.
   Si hace falta una cuenta, un servicio u otro programa, se dice aquí.
2. *(La instalación la agrega el sitio, con la orden que toma la versión de OpenTepache aunque la
   distribución traiga otra: `apt install -t <suite>-opentepache`. El texto no la repite.)*
3. **Preparación**, solo si hace falta: archivos de ejemplo pequeños o la activación en la shell.
4. **De 3 a 6 secciones de tarea** (`##`), de lo más simple a lo más útil. El título dice lo que se
   logra: «Cambia un valor», no «El operador de asignación».
5. **Problemas comunes** (`## Problemas comunes` / `## Common problems`): de 2 a 4, reales y
   comprobados.
6. **Para seguir** (`## Para seguir` / `## Next steps`): de 1 a 3 enlaces, el primero a la
   documentación oficial.

Entre 500 y 1000 palabras sin contar el código; hasta 1400 si cubre varios paquetes. No se usa `#`
(el título sale de los metadatos) ni se baja de `###`.

## 3. Tono

- Se habla de tú y en presente. En inglés, *you* e imperativo.
- Frases cortas, una idea por párrafo. Primero para qué sirve, luego la orden.
- Palabras corrientes. Un término técnico se explica la primera vez que aparece.
- Sin publicidad: nada de «potente», «increíble» o «revolucionario». Tampoco «simplemente»,
  «solo tienes que» ni «es fácil».
- Sin chistes, emojis, signos de exclamación ni frases de relleno («en este tutorial veremos»).
- Las ventajas se cuentan con hechos comprobados. No se afirma que algo es más rápido sin medirlo.
- No se menciona cómo se escribió el texto ni quién lo revisó.
- En español se dice «orden» y no «comando», «archivo», «carpeta», «terminal» y «equipo», como en el
  resto del sitio. El español es neutro y no es una traducción palabra por palabra.

## 4. Órdenes y resultados

- Las órdenes van en bloques `sh`, sin `$` delante, para poder copiarlas. El resultado va aparte, en
  un bloque `text`, y es el real; si se recorta, se marca con `…`.
- Los bloques `sh` de una página se ejecutan de arriba abajo en la misma sesión de Bash y funcionan.
- Los archivos de ejemplo se crean con `cat > archivo <<'EOF'` dentro de un bloque `sh`, en una
  carpeta propia que se crea al empezar.
- Una orden que no se puede comprobar en un contenedor va en un bloque `sh norun`, y el PR dice por
  qué. Ejemplos: necesita una cuenta, un clúster o hardware.
- La configuración de la shell se muestra para Bash; para Zsh y Fish, en una línea si cambia.
- Las teclas de los programas de pantalla completa van en una tabla «Tecla | Qué hace», con las que
  hacen falta para la tarea, no todas.
- Se usa el nombre de la orden que instala el paquete (`fdfind`, `scc-cli`, `act-cli`). Si upstream
  usa otro, se explica una vez.
- Cada opción que aparece se explica. No se dan listas de opciones: para eso está `--help`.

## 5. Seguridad

- Nunca `curl … | sh`, desactivar la verificación de TLS, `chmod 777` ni instalar programas fuera de
  APT.
  Excepción: las herramientas cuya función es instalar otras (aqua, bob, fnm, uv). Su tutorial dice al
  principio que lo que instalan no pasa por APT ni recibe sus actualizaciones.
- `sudo` solo con APT o si la tarea lo exige, diciendo por qué.
- Antes de una orden que borra, sobrescribe o envía datos fuera del equipo, se avisa y, si existe, se
  muestra primero cómo ver el efecto sin aplicarlo.
- Sin credenciales, ni inventadas que parezcan reales. Dominios `example.com`, direcciones de
  `192.0.2.0/24` y nombres ficticios.
- Si la herramienta envía datos a un servicio de terceros por omisión, se dice al principio.

## 6. Contenido propio

El texto y los ejemplos son propios. La documentación oficial se consulta y se enlaza, no se copia ni
se traduce. No se nombran otros repositorios de paquetes. Sin HTML, imágenes ni recursos externos.

## 7. Revisión

Quien revisa no es quien redactó y no da nada por hecho:

1. Instala los paquetes desde OpenTepache en un contenedor limpio y comprueba que las versiones son
   las de `tested`.
2. Ejecuta todos los bloques `sh` en orden, en cada idioma, y compara los resultados con el texto.
3. Contrasta cada afirmación con `--help`, el manual o la documentación oficial de esa versión.
4. Comprueba esta guía punto por punto, que los dos idiomas digan lo mismo y que los enlaces abran.
5. Corrige lo que esté mal y vuelve al paso 2. Lo que no pueda resolver lo deja escrito en el
   informe; ese tutorial no se publica.
