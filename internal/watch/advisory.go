package watch

import (
	"slices"
	"strings"
)

// Advisory es un aviso de seguridad publicado: del repositorio upstream o de
// la base global de avisos de GitHub (specs/016-security-cooldown,
// data-model.md §3).
type Advisory struct {
	ID       string // GHSA-…
	Severity string // low, medium, high, critical o vacío
	Summary  string
	URL      string
	// Withdrawn es un aviso retirado: no cuenta.
	Withdrawn bool
	// Patched son las versiones corregidas, ya normalizadas
	// (PatchedVersions).
	Patched []string
}

// PatchedVersions normaliza el texto de versiones corregidas de un aviso
// (research D2): separa por comas y quita espacios, operadores (>=, >, =) y
// una v inicial. Descarta lo que no empieza por un dígito.
func PatchedVersions(text string) []string {
	var out []string
	for _, f := range strings.Split(text, ",") {
		f = strings.TrimSpace(f)
		f = strings.TrimLeft(f, ">=")
		f = strings.TrimSpace(f)
		f = strings.TrimPrefix(f, "v")
		if f == "" || f[0] < '0' || f[0] > '9' || strings.ContainsAny(f, " \t") {
			continue
		}
		out = append(out, f)
	}
	return out
}

// inSeries indica si v es p o una versión de su misma serie: las que empiezan
// con p sin su último componente (0.172.3 → 0.172.x). Una p sin puntos solo
// se admite a sí misma (FR-001).
func inSeries(v, p string) bool {
	if v == p {
		return true
	}
	i := strings.LastIndex(p, ".")
	return i > 0 && strings.HasPrefix(v, p[:i+1])
}

// Fixes devuelve los avisos que hacen de v una versión de seguridad respecto
// a current (FR-001): no retirados y con alguna versión corregida P mayor que
// current, menor o igual que v y de la misma serie que v. La severidad no
// importa. El resultado va ordenado por ID, sin repetidos.
func Fixes(current, v string, advs []Advisory) []Advisory {
	var out []Advisory
	for _, a := range advs {
		if a.Withdrawn || slices.ContainsFunc(out, func(o Advisory) bool { return o.ID == a.ID }) {
			continue
		}
		for _, p := range a.Patched {
			if Compare(p, current) > 0 && Compare(v, p) >= 0 && inSeries(v, p) {
				out = append(out, a)
				break
			}
		}
	}
	slices.SortFunc(out, func(a, b Advisory) int { return strings.Compare(a.ID, b.ID) })
	return out
}
