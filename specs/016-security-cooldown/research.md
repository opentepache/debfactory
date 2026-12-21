# Research: Versiones de seguridad con espera corta

Decisiones de la fase 016. Las de la spec (6 h, cualquier severidad, identificador solo declarado,
solo avisos revisados de la base global, vía rápida por serie, revisión al cumplir) ya están en
`spec.md` § Clarifications; aquí va el cómo.

## D1. Fuentes y endpoints

**Decision**: dos consultas REST, ambas con el token de la App que ya usa el detector:

- Repositorio upstream (solo `forge: github`):
  `GET /repos/{upstream}/security-advisories?state=published&sort=published&direction=desc&per_page=100`.
  Cada aviso trae `ghsa_id`, `severity`, `summary`, `html_url`, `withdrawn_at` y
  `vulnerabilities[].patched_versions` (texto libre: `v0.172.3`, `0.171.1`, a veces con operador o
  lista separada por comas).
- Base global (solo si el manifiesto declara `watch.advisory_db`):
  `GET /advisories?type=reviewed&ecosystem={ecosystem}&affects={package}&per_page=100`.
  Cada aviso trae `vulnerabilities[].package.{ecosystem,name}` y `first_patched_version`.

Las dos responden sin autenticación para repositorios públicos (comprobado el 2026-12-16 con
`gohugoio/hugo`), así que el token de instalación de la App, limitado a `packages`, basta: no hace
falta ningún permiso nuevo.

Solo se lee la primera página (100 avisos, los más recientes primero). Un aviso que corrige una
versión mayor que la del manifiesto es por fuerza reciente; un proyecto con más de 100 avisos
publicados desde la versión que tenemos no existe en el catálogo.

**Rationale**: son las fuentes que eligió el mantenedor; `type=reviewed` en la consulta aplica la
aclaración 3 en el servidor.

**Alternatives considered**: GraphQL `securityVulnerabilities` (otra API, otro presupuesto de
puntos); OSV.dev (fuente externa nueva, contra IX); notas del release (descartado en la spec).

## D2. Versión corregida y regla de serie

**Decision**: `watch.PatchedVersions(text)` normaliza cada entrada: separa por comas, quita
espacios, operadores (`>=`, `>`, `=`) y una `v` inicial. Una entrada vacía o que no empieza por
dígito se descarta. En la base global se usa `first_patched_version` y solo de las entradas cuyo
paquete coincide con `watch.advisory_db`.

`watch.Fixes(current, v, advisories)` devuelve los avisos no retirados con alguna versión corregida
P tal que `Compare(P, current) > 0`, `Compare(v, P) >= 0` y `v` está en la serie de P: `v == P`, o
P tiene al menos un punto y `v` empieza por `P` sin su último componente más un punto
(`0.172.3` → `0.172.`). Una P sin puntos solo admite `v == P`.

**Rationale**: comparación de dpkg ya probada (`watch.Compare`); la serie por prefijo de texto
evita interpretar esquemas de versión.

**Alternatives considered**: usar `vulnerable_version_range` (rangos con sintaxis por ecosistema,
más frágil y no lo pide la spec).

## D3. Dónde entra en el flujo

**Decision**: `watch.Pick` recibe la espera por versión en lugar de una duración fija:

```go
Pick(current, tagTmpl string, ignoreFlag bool, releases []Release, now time.Time,
    wait func(version string) time.Duration) (cand *Candidate, waiting *Waiting, next time.Time)
```

`next` es el momento más temprano en que alguna versión en espera cumplirá su espera (cero si no
hay ninguna). `watchPackage` lo llama dos veces como mucho:

1. Con la espera normal para todas. Si no queda ninguna versión en espera (`next` cero), termina
   como hoy: cero peticiones nuevas (FR-006, SC-003).
2. Si hay alguna en espera y queda presupuesto (`rate.Remaining > rate_reserve`), consulta los
   avisos (D1) y repite `Pick` con `wait(v) = security_cooldown` si `Fixes` no está vacío y
   `cooldown` si lo está. La candidata guarda sus avisos (`Candidate.Advisories`).

Si una consulta falla (red, 4xx salvo 404, 5xx, JSON ilegible), la segunda pasada usa la espera
normal, el paquete suma `avisos: error (<causa>)` al resumen y el error va a `cycleErr`, que abre o
actualiza el issue `watch` del ciclo como un error de releases (principio VIII). Un 404 cuenta como
"sin avisos". Si se agota el presupuesto (`RateLimitError` o `Remaining <= rate_reserve`), se usa
la espera normal y solo se anota `avisos: sin presupuesto` (no es un fallo). En ningún caso el
paquete queda pendiente (FR-008).

**Rationale**: la lógica pura sigue en `internal/watch` (probada sin E/S); el coste de API solo
aparece cuando hay versiones esperando.

## D4. Caché de avisos

**Decision**: las respuestas de avisos se guardan en `watchState` con su ETag, como los releases
(`Advisories map[string]cachedReleases`, clave `repo:<upstream>` o `db:<ecosystem>/<package>`).
Una respuesta 304 no gasta presupuesto de la API.

## D5. Revisión al cumplir la espera (FR-014 a FR-016)

**Decision**: `watchState.Due map[string]time.Time` (paquete → momento de la siguiente revisión).
Al terminar `watchPackage` se guarda:

- si hay versiones en espera: el mínimo entre `next` y, para las que esperan la normal, su
  publicación + `security_cooldown` (para notar un aviso publicado en sus primeras horas);
- si no hay ninguna: se borra la entrada.

En `cycle`, cuando el ciclo completo no ha vencido, se toman los paquetes con `Due <= now`. Si no
hay ninguno, termina como hoy, sin `git fetch` ni peticiones (SC-003). Si hay, hace `git fetch`,
lista los PR y corre `watchPackage` solo para ellos, con `full=false` (no toca `LastCycle`,
`Pending` ni los issues de límite). El resumen dice `revisión parcial`.

Un aviso publicado después de esa revisión anticipada se nota en el siguiente ciclo completo (24 h
como mucho), que vuelve a consultar los avisos de todo lo que espera.

Si el estado se pierde, `Due` está vacío y todo funciona con ciclos completos (FR-016).

**Alternatives considered**: bajar `watch.interval` (4× peticiones, descartado por el
mantenedor); consultar avisos cada hora para todo lo que espera (más peticiones por poca ganancia).

## D6. Configuración

**Decision**: `watch.security_cooldown` (Duration, opcional, por defecto 6 h). `Validate` rechaza
un valor negativo o mayor que `CooldownDuration()`. `ci.labels.security` (por defecto `security`)
es el nombre de la etiqueta, junto a `rebuild_all`.

## D7. Manifiesto

**Decision**: `watch.advisory_db: {ecosystem, package}` opcional. `ecosystem` es el enum de la
base global de GitHub (`actions, composer, erlang, go, maven, npm, nuget, other, pip, pub,
rubygems, rust, swift`); `package` es texto no vacío. Sin el campo no se consulta la base global
(FR-003). Ningún manifiesto de `packages` lo llena en esta fase.

## D8. PR

**Decision**:

- Título: `<pkg>: <from> → <to> (seguridad)`.
- Etiqueta: `ci.labels.security`, que crea `ci doctor --fix` como las demás. **Por verificar
  antes de T014** en la documentación de GitHub. Verificado (2026-12-16, "Permissions required
  for GitHub Apps"): `POST /repos/{o}/{r}/issues/{n}/labels` y `DELETE …/labels/{name}` aparecen
  en las secciones *Issues* y *Pull requests*, ambas con acceso write, para tokens de instalación
  y con la marca de "cualquiera de un conjunto de permisos": basta *Pull requests: write*, sin
  permiso nuevo para la App. El detector la pone
  con `POST /repos/{repo}/issues/{n}/labels` y la quita con `DELETE …/labels/{name}` al actualizar
  un PR que deja de ser de seguridad (FR-010). La App ya tiene *Pull requests: write*, que basta
  para etiquetar PRs. Si la llamada falla, el PR se abre igual (título y tabla ya lo marcan) y el
  ciclo registra el error.
- Cuerpo: la fila `Publicada upstream` dice qué espera se cumplió (`espera de seguridad de 6h`) y,
  debajo de la tabla, `### Avisos de seguridad` con `| Aviso | Severidad | Resumen |`, el GHSA
  enlazado a su `html_url`. Los textos de upstream (resumen) pasan por el mismo escape de Markdown
  que el resto del cuerpo (sin `|` ni saltos de línea).
- El auto-merge no se toca (FR-011).

## D9. Pruebas

**Decision**: lógica pura en `internal/watch` (tablas: `PatchedVersions`, `Fixes` con la regla de
serie, `Pick` con espera por versión y `next`). Flujo en `internal/ci/watch_test.go` con el
servidor falso de GitHub de las pruebas de specs/005, que gana los dos endpoints de avisos y los
de etiquetas; datos reales de hugo de diciembre de 2026 para SC-005. `internal/forge` prueba el
parseo y los errores con `httptest`.
