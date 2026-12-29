package license

import (
	_ "embed"
	"slices"
	"strings"
	"sync"

	"github.com/google/licensecheck"
)

// vimLRE es el texto de la licencia Vim de SPDX (license-list-data,
// text/Vim.txt) como patrón de licensecheck, que no la trae. La frase del
// mantenedor es un comodín: el texto actual de Vim la cambió por "The current
// maintainers are listed here: …" (p. ej. en el LICENSE.txt de neovim).
//
//go:embed vim.lre
var vimLRE string

// unicode3LRE es el texto de la licencia Unicode-3.0 de SPDX
// (license-list-data, text/Unicode-3.0.txt), que licensecheck no trae, con
// los años del copyright como comodín. La usan los crates de ICU4X
// (specs/014).
//
//go:embed unicode3.lre
var unicode3LRE string

// extra son las licencias que se reconocen además de las de licensecheck.
var extra = []licensecheck.License{
	{ID: "Vim", Type: licensecheck.Notice, LRE: vimLRE, URL: "https://spdx.org/licenses/Vim.html"},
	{ID: "Unicode-3.0", Type: licensecheck.Notice, LRE: unicode3LRE, URL: "https://spdx.org/licenses/Unicode-3.0.html"},
}

var scanner = sync.OnceValue(func() *licensecheck.Scanner {
	s, err := licensecheck.NewScanner(append(licensecheck.BuiltinLicenses(), extra...))
	if err != nil {
		panic("licencias de debfactory: " + err.Error())
	}
	return s
})

// Detection es el resultado de identificar un texto de licencia.
type Detection struct {
	IDs      []string // identificadores detectados, sin repetir, en orden de aparición
	Coverage float64  // porcentaje del texto cubierto por licencias conocidas
}

// Detect identifica el texto con google/licensecheck, localmente, con sus
// licencias más las de extra. No cuenta el aviso de ejemplo sin rellenar que
// las licencias GNU traen al final (ver isSampleNotice).
func Detect(text []byte) Detection {
	cov := scanner().Scan(text)
	d := Detection{Coverage: cov.Percent}
	for i, m := range cov.Match {
		if m.IsURL || isSampleNotice(text, cov.Match[:i], m) {
			continue
		}
		if !slices.Contains(d.IDs, m.ID) {
			d.IDs = append(d.IDs, m.ID)
		}
	}
	return d
}

// isSampleNotice indica si m es el aviso de ejemplo del apéndice "How to Apply
// These Terms" de una licencia GNU cuyo texto completo ya está en prev. Ese
// aviso dice "or (at your option) any later version", pero no es una
// declaración del autor: el texto ya se identificó como GPL-3.0, y si es -only u
// -or-later lo decide el manifiesto. licensecheck lo da por parte de la licencia
// solo con los marcadores <…> de la FSF; con los {…} de la plantilla que usó
// GitHub, lo cuenta aparte como GPL-3.0-or-later. Si el autor rellenó el aviso,
// el marcador no está y la coincidencia cuenta.
func isSampleNotice(text []byte, prev []licensecheck.Match, m licensecheck.Match) bool {
	base, ok := strings.CutSuffix(m.ID, "-or-later")
	if !ok || !versioned[base] {
		return false
	}
	for _, p := range prev {
		if p.IsURL || p.ID != base || p.End > m.Start {
			continue
		}
		if strings.Contains(string(text[p.End:m.End]), "{one line to give the ") {
			return true
		}
	}
	return false
}

// Span es una licencia identificada y su posición (bytes) en el texto.
type Span struct {
	ID         string
	Start, End int
}

// Spans devuelve las licencias identificadas en el texto con su posición, en
// orden de aparición (sin las que solo son una URL).
func Spans(text []byte) []Span {
	var out []Span
	for _, m := range scanner().Scan(text).Match {
		if !m.IsURL {
			out = append(out, Span{ID: m.ID, Start: m.Start, End: m.End})
		}
	}
	return out
}
