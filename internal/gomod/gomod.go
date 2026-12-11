// Package gomod lee los formatos de módulos de Go que necesita el nivel 2 con
// deps.manager: go (specs/013-go-source-builds, research D3 y D7): la línea
// go de go.mod, go.sum, vendor/modules.txt, el escape de rutas de la caché y
// del proxy, el hash h1: de un zip de módulo y el orden de versiones de Go.
// Es puro: no usa red ni contenedores.
package gomod

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// GoVersion devuelve la versión de la línea go de go.mod. Sin línea go, Go
// supone 1.16.
func GoVersion(gomod []byte) (string, error) {
	sc := bufio.NewScanner(bytes.NewReader(gomod))
	for sc.Scan() {
		line := strings.TrimSpace(stripComment(sc.Text()))
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "go" {
			if _, ok := parseGo(f[1]); !ok {
				return "", fmt.Errorf("go.mod: versión de Go inválida %q", f[1])
			}
			return f[1], nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "1.16", nil
}

func stripComment(s string) string {
	if i := strings.Index(s, "//"); i >= 0 {
		return s[:i]
	}
	return s
}

// goVer es una versión de Go: 1.27 (lenguaje), 1.27rc1 (prerelease) o
// 1.27.0 (release).
type goVer struct {
	major, minor int
	kind         int // 0 lenguaje, 1 alpha, 2 beta, 3 rc, 4 release
	n            int // número de prerelease o patch
}

func parseGo(s string) (goVer, bool) {
	var v goVer
	maj, rest, ok := strings.Cut(s, ".")
	if !ok {
		return v, false
	}
	var err error
	if v.major, err = strconv.Atoi(maj); err != nil {
		return v, false
	}
	i := 0
	for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i == 0 {
		return v, false
	}
	v.minor, _ = strconv.Atoi(rest[:i])
	rest = rest[i:]
	switch {
	case rest == "":
		v.kind = 0
		// Antes de 1.21 no había versión de lenguaje distinta: 1.20 es
		// 1.20.0.
		if v.major == 1 && v.minor < 21 {
			v.kind = 4
		}
		return v, true
	case strings.HasPrefix(rest, "."):
		v.kind = 4
		n, err := strconv.Atoi(rest[1:])
		v.n = n
		return v, err == nil && rest[1:] != ""
	}
	for k, p := range []string{"alpha", "beta", "rc"} {
		if strings.HasPrefix(rest, p) {
			n, err := strconv.Atoi(rest[len(p):])
			v.kind, v.n = k+1, n
			return v, err == nil
		}
	}
	return v, false
}

// ValidGo dice si s es una versión de Go reconocible.
func ValidGo(s string) bool { _, ok := parseGo(s); return ok }

// CompareGo compara versiones de Go con las reglas de go.dev/doc/toolchain:
// 1.27 < 1.27rc1 < 1.27.0 < 1.27.1 < 1.28. Una versión inválida es menor que
// cualquier válida.
func CompareGo(a, b string) int {
	va, oka := parseGo(a)
	vb, okb := parseGo(b)
	switch {
	case !oka && !okb:
		return strings.Compare(a, b)
	case !oka:
		return -1
	case !okb:
		return 1
	}
	for _, d := range [][2]int{{va.major, vb.major}, {va.minor, vb.minor}, {va.kind, vb.kind}, {va.n, vb.n}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Sum es go.sum: "ruta versión" -> hash h1: del zip del módulo. Las líneas
// /go.mod (hash del go.mod) no entran.
type Sum map[string]string

// ParseSum lee go.sum.
func ParseSum(data []byte) (Sum, error) {
	s := Sum{}
	for i, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 3 {
			return nil, fmt.Errorf("go.sum:%d: línea inválida", i+1)
		}
		if strings.HasSuffix(f[1], "/go.mod") {
			continue
		}
		s[f[0]+" "+f[1]] = f[2]
	}
	return s, nil
}

// Hash devuelve el h1: de ruta@versión, o "" si go.sum no lo tiene.
func (s Sum) Hash(path, version string) string { return s[path+" "+version] }

// Module es un módulo de vendor/modules.txt con al menos un paquete
// vendorizado.
type Module struct {
	Path, Version string
	// Replace es el reemplazo: vacío; una ruta local (./x, ../x o absoluta)
	// sin versión; o un módulo con ReplaceVersion.
	Replace, ReplaceVersion string
}

// Local dice si el módulo se reemplaza por un directorio del fuente.
func (m Module) Local() bool { return m.Replace != "" && m.ReplaceVersion == "" }

// Source es la ruta y la versión que se bajan: las del reemplazo si lo hay.
func (m Module) Source() (string, string) {
	if m.Replace != "" && m.ReplaceVersion != "" {
		return m.Replace, m.ReplaceVersion
	}
	return m.Path, m.Version
}

// ParseModulesTxt lee vendor/modules.txt y devuelve los módulos que aportan
// al menos un paquete, en el orden del archivo. Los módulos sin paquetes
// (requeridos pero sin nada importado) y las líneas de reemplazo comodín
// ("# a => b v") no entran.
func ParseModulesTxt(data []byte) ([]Module, error) {
	var out []Module
	var cur *Module
	pkgs := 0
	flush := func() {
		if cur != nil && pkgs > 0 {
			out = append(out, *cur)
		}
		cur, pkgs = nil, 0
	}
	for i, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, "## "):
		case strings.HasPrefix(line, "# "):
			flush()
			left, right, hasRepl := strings.Cut(strings.TrimPrefix(line, "# "), " => ")
			lf := strings.Fields(left)
			if len(lf) == 1 && hasRepl {
				continue // reemplazo comodín, ya aplicado en su módulo
			}
			if len(lf) != 2 {
				return nil, fmt.Errorf("modules.txt:%d: línea de módulo inválida", i+1)
			}
			m := Module{Path: lf[0], Version: lf[1]}
			if hasRepl {
				rf := strings.Fields(right)
				switch len(rf) {
				case 1:
					m.Replace = rf[0]
				case 2:
					m.Replace, m.ReplaceVersion = rf[0], rf[1]
				default:
					return nil, fmt.Errorf("modules.txt:%d: reemplazo inválido", i+1)
				}
			}
			cur = &m
		default:
			if cur == nil {
				return nil, fmt.Errorf("modules.txt:%d: paquete sin módulo", i+1)
			}
			pkgs++
		}
	}
	flush()
	return out, nil
}

// EscapePath escapa una ruta o versión de módulo para la caché y el proxy:
// cada mayúscula pasa a ! más su minúscula.
func EscapePath(p string) string {
	var b strings.Builder
	for _, r := range p {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// HashZip calcula el hash h1: de un zip de módulo (algoritmo Hash1 de
// golang.org/x/mod/sumdb/dirhash): por cada archivo, en orden de nombre, la
// línea "<sha256 hex>  <nombre>\n"; el resultado es el sha256 de esas líneas
// en base64, con el prefijo h1:.
func HashZip(path string) (string, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}
	defer z.Close()
	files := map[string]*zip.File{}
	var names []string
	for _, f := range z.File {
		if strings.Contains(f.Name, "\n") {
			return "", fmt.Errorf("%s: nombre de archivo con salto de línea", path)
		}
		if _, dup := files[f.Name]; dup {
			return "", fmt.Errorf("%s: archivo repetido %s", path, f.Name)
		}
		files[f.Name] = f
		names = append(names, f.Name)
	}
	sort.Strings(names)
	summary := sha256.New()
	for _, n := range names {
		r, err := files[n].Open()
		if err != nil {
			return "", err
		}
		h := sha256.New()
		_, err = io.Copy(h, r)
		r.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(summary, "%x  %s\n", h.Sum(nil), n)
	}
	return "h1:" + base64.StdEncoding.EncodeToString(summary.Sum(nil)), nil
}
