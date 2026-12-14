// Package cargolock lee los archivos de cargo que necesita el nivel 2 en Rust
// (specs/014-rust-source-builds, data-model §Crates): Cargo.lock, el
// rust-version de Cargo.toml, los .cargo-checksum.json del vendor, las claves
// de un .cargo/config.toml y la salida de `cargo tree`. Es puro: no ejecuta
// cargo ni descarga nada. Lee TOML con un lector propio y mínimo (toml.go),
// sin dependencias nuevas.
package cargolock

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// CratesIO es el origen de crates.io en Cargo.lock.
const CratesIO = "registry+https://github.com/rust-lang/crates.io-index"

// cratesIOSparse es el mismo registro por el protocolo sparse.
const cratesIOSparse = "sparse+https://index.crates.io/"

// Package es un paquete de Cargo.lock.
type Package struct {
	Name, Version string
	Source        Source
	Checksum      string // sha256 del .crate; solo los de un registro
}

// ID es "<nombre> <versión>".
func (p Package) ID() string { return p.Name + " " + p.Version }

// Source es el campo source de Cargo.lock; vacío en un crate local.
type Source string

// SourceKind es el tipo de origen de un crate.
type SourceKind int

const (
	Unknown  SourceKind = iota // otro registro u origen: no se admite
	Registry                   // crates.io
	Git                        // repositorio git fijado por commit
	Local                      // parte del fuente (workspace o path)
)

// Kind clasifica el origen.
func (s Source) Kind() SourceKind {
	switch {
	case s == "":
		return Local
	case s == CratesIO || s == cratesIOSparse:
		return Registry
	case strings.HasPrefix(string(s), "git+"):
		return Git
	}
	return Unknown
}

var commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// GitURL es la URL del repositorio de un crate de git, sin ?rev=… ni #commit.
func (s Source) GitURL() (string, error) {
	rest, ok := strings.CutPrefix(string(s), "git+")
	if !ok {
		return "", fmt.Errorf("origen %q: no es git", s)
	}
	rest, _, _ = strings.Cut(rest, "#")
	rest, _, _ = strings.Cut(rest, "?")
	if rest == "" {
		return "", fmt.Errorf("origen %q: sin URL", s)
	}
	return rest, nil
}

// GitCommit es el commit al que Cargo.lock fija un crate de git: lo que va
// tras "#", con sus 40 dígitos hexadecimales.
func (s Source) GitCommit() (string, error) {
	if s.Kind() != Git {
		return "", fmt.Errorf("origen %q: no es git", s)
	}
	_, c, ok := strings.Cut(string(s), "#")
	if !ok || !commitRe.MatchString(c) {
		return "", fmt.Errorf("origen %q: Cargo.lock no fija el commit completo (40 dígitos hexadecimales)", s)
	}
	return c, nil
}

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ParseLock lee un Cargo.lock de versión 3 o 4 y devuelve sus paquetes en el
// orden del archivo (cargo los ordena por nombre, versión y origen).
func ParseLock(data []byte) ([]Package, error) {
	t, err := parseTOML(data)
	if err != nil {
		return nil, fmt.Errorf("Cargo.lock: %v", err)
	}
	v, _ := t["version"].(rawValue)
	if v != "3" && v != "4" {
		return nil, fmt.Errorf("Cargo.lock: versión %q no admitida (se admiten 3 y 4; regenéralo con un cargo reciente)", string(v))
	}
	list, _ := t["package"].([]any)
	var out []Package
	for i, x := range list {
		pt, _ := x.(table)
		p := Package{}
		p.Name, _ = pt["name"].(string)
		p.Version, _ = pt["version"].(string)
		src, _ := pt["source"].(string)
		p.Source = Source(src)
		p.Checksum, _ = pt["checksum"].(string)
		switch {
		case p.Name == "" || p.Version == "":
			return nil, fmt.Errorf("Cargo.lock: package[%d] sin name o version", i)
		case p.Source.Kind() == Registry && !sha256Re.MatchString(p.Checksum):
			return nil, fmt.Errorf("Cargo.lock: %s sin checksum sha256", p.ID())
		}
		out = append(out, p)
	}
	return out, nil
}

// RustVersion es el rust-version de un Cargo.toml: el de [package] o, si lo
// hereda (rust-version.workspace = true) o es un workspace virtual, el de
// [workspace.package]. Vacío si no declara ninguno.
func RustVersion(cargoToml []byte) (string, error) {
	t, err := parseTOML(cargoToml)
	if err != nil {
		return "", fmt.Errorf("Cargo.toml: %v", err)
	}
	if pkg, ok := t["package"].(table); ok {
		if v, ok := pkg["rust-version"].(string); ok {
			return v, nil
		}
	}
	if ws, ok := t["workspace"].(table); ok {
		if pkg, ok := ws["package"].(table); ok {
			if v, ok := pkg["rust-version"].(string); ok {
				return v, nil
			}
		}
	}
	return "", nil
}

// CompareRust compara dos versiones de Rust: 1.95 = 1.95.0 < 1.99.1 < 1.100.0.
func CompareRust(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(pa), len(pb)) {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Checksum es un .cargo-checksum.json: sha256 de cada archivo del crate y el
// del .crate (nulo en un crate de git).
type Checksum struct {
	Files   map[string]string `json:"files"`
	Package *string           `json:"package"`
}

// ReadChecksum lee un .cargo-checksum.json.
func ReadChecksum(path string) (*Checksum, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Checksum
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	if c.Files == nil {
		c.Files = map[string]string{}
	}
	return &c, nil
}

// WriteChecksum escribe un .cargo-checksum.json de forma determinista: claves
// ordenadas, sin espacios ni salto de línea final.
func WriteChecksum(path string, c *Checksum) error {
	if c.Files == nil {
		c.Files = map[string]string{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		return err
	}
	return os.WriteFile(path, bytes.TrimSuffix(buf.Bytes(), []byte("\n")), 0o644)
}

// ConfigEntry es una clave completa de un .cargo/config.toml con sus valores
// escalares (uno, o los de una lista).
type ConfigEntry struct {
	Key    string
	Values []string
}

// ConfigKeys aplana un .cargo/config.toml: cada valor escalar o lista de
// escalares con su clave completa (source.crates-io.replace-with, env.CC,
// target.<triple>.rustflags…), ordenadas por clave. Las tablas dentro de una
// lista llevan su índice (a.0.b).
func ConfigKeys(data []byte) ([]ConfigEntry, error) {
	t, err := parseTOML(data)
	if err != nil {
		return nil, err
	}
	var out []ConfigEntry
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch x := v.(type) {
		case table:
			for k, sub := range x {
				walk(joinKey(prefix, k), sub)
			}
		case []any:
			var vals []string
			for i, e := range x {
				switch y := e.(type) {
				case table, []any:
					walk(joinKey(prefix, strconv.Itoa(i)), y)
				default:
					vals = append(vals, scalar(y))
				}
			}
			if len(vals) > 0 || len(x) == 0 {
				out = append(out, ConfigEntry{Key: prefix, Values: vals})
			}
		default:
			out = append(out, ConfigEntry{Key: prefix, Values: []string{scalar(x)}})
		}
	}
	walk("", t)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func joinKey(prefix, k string) string {
	if prefix == "" {
		return k
	}
	return prefix + "." + k
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case rawValue:
		return string(x)
	}
	return fmt.Sprint(v)
}

// PkgID es un paquete de la salida de cargo tree.
type PkgID struct {
	Name, Version string
	Local         bool // del fuente (su origen es una ruta)
}

func (p PkgID) String() string { return p.Name + " " + p.Version }

// ParseTree lee la salida de `cargo tree --prefix none -f '{p}'` y devuelve
// los paquetes sin repetir, ordenados por nombre y versión. Ignora las marcas
// (*) y (proc-macro) y las líneas vacías entre raíces.
func ParseTree(out []byte) ([]PkgID, error) {
	seen := map[string]PkgID{}
	for n, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, rest, ok := strings.Cut(line, " ")
		ver, rest, _ := strings.Cut(rest, " ")
		if !ok || !strings.HasPrefix(ver, "v") || len(ver) < 2 {
			return nil, fmt.Errorf("cargo tree: línea %d inesperada: %q", n+1, line)
		}
		id := PkgID{Name: name, Version: ver[1:]}
		for _, part := range strings.Split(rest, ") ") {
			part = strings.TrimSuffix(strings.TrimPrefix(part, "("), ")")
			if strings.HasPrefix(part, "/") {
				id.Local = true
			}
		}
		if prev, ok := seen[id.String()]; ok {
			id.Local = id.Local || prev.Local
		}
		seen[id.String()] = id
	}
	ids := make([]PkgID, 0, len(seen))
	for _, id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if ids[i].Name != ids[j].Name {
			return ids[i].Name < ids[j].Name
		}
		return ids[i].Version < ids[j].Version
	})
	return ids, nil
}

// Build es una compilación declarada en deps.builds (research D5).
type Build struct {
	Name            string
	Targets         []string // vacío: la del host
	Packages        []string // vacío: lo que cargo compila por defecto
	DefaultFeatures bool
	Features        []string
}

// Args son los argumentos de cargo de la compilación, en orden fijo: los usan
// `cargo tree` (cierre) y debian/upstream/cargo.mk.
func (b Build) Args() []string {
	var a []string
	for _, t := range b.Targets {
		a = append(a, "--target", t)
	}
	for _, p := range b.Packages {
		a = append(a, "-p", p)
	}
	if !b.DefaultFeatures {
		a = append(a, "--no-default-features")
	}
	if len(b.Features) > 0 {
		a = append(a, "--features", strings.Join(b.Features, ","))
	}
	return a
}

// BuildArgs es b.Args().
func BuildArgs(b Build) []string { return b.Args() }

// MakeVar es el nombre de la variable de cargo.mk de una compilación:
// CARGO_BUILD_<NOMBRE> en mayúsculas, con "-" como "_".
func MakeVar(name string) string {
	return "CARGO_BUILD_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

// ErrNoLock es un fuente sin Cargo.lock (research D3 punto 6).
var ErrNoLock = errors.New("el fuente no trae Cargo.lock; sin él no hay versiones fijas que verificar")

// SortedIDs ordena paquetes por (nombre, versión), el orden de los crates en
// el lockfile (research D6).
func SortedIDs(pkgs []Package) []Package {
	out := slices.Clone(pkgs)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Version < out[j].Version
	})
	return out
}

// PackageID es el nombre y la versión de [package] de un Cargo.toml (el
// normalizado de un crate vendorizado los trae literales). Error si falta
// alguno o el archivo no es TOML.
func PackageID(cargoToml []byte) (name, version string, err error) {
	t, err := parseTOML(cargoToml)
	if err != nil {
		return "", "", fmt.Errorf("Cargo.toml: %v", err)
	}
	pkg, _ := t["package"].(table)
	name, _ = pkg["name"].(string)
	version, _ = pkg["version"].(string)
	if name == "" || version == "" {
		return "", "", errors.New("Cargo.toml: [package] sin name o version literales")
	}
	return name, version, nil
}

// SourceReplacement es la configuración de cargo que reemplaza crates.io y
// cada repositorio git de pkgs por el directorio vendorizado dir (research
// D5): la que escribe `cargo vendor`, en orden fijo.
func SourceReplacement(pkgs []Package, dir string) string {
	var b strings.Builder
	b.WriteString("[source.crates-io]\nreplace-with = \"vendored-sources\"\n")
	seen := map[string]bool{}
	var gits []string
	for _, p := range pkgs {
		if p.Source.Kind() != Git {
			continue
		}
		key, _, _ := strings.Cut(string(p.Source), "#")
		if !seen[key] {
			seen[key] = true
			gits = append(gits, key)
		}
	}
	sort.Strings(gits)
	for _, key := range gits {
		u, q, _ := strings.Cut(strings.TrimPrefix(key, "git+"), "?")
		fmt.Fprintf(&b, "\n[source.%s]\ngit = %s\n", strconv.Quote(key), strconv.Quote(u))
		for _, kv := range strings.Split(q, "&") {
			k, v, ok := strings.Cut(kv, "=")
			if ok && (k == "rev" || k == "branch" || k == "tag") {
				// Cargo.lock v4 codifica la query (branch=release%2F1.0);
				// la configuración lleva el valor tal cual.
				if d, err := url.PathUnescape(v); err == nil {
					v = d
				}
				fmt.Fprintf(&b, "%s = %s\n", k, strconv.Quote(v))
			}
		}
		b.WriteString("replace-with = \"vendored-sources\"\n")
	}
	fmt.Fprintf(&b, "\n[source.vendored-sources]\ndirectory = %s\n", strconv.Quote(dir))
	return b.String()
}

// PackageName es el nombre de [package] de un Cargo.toml de un repositorio,
// donde la versión puede venir del workspace. Vacío si no declara paquete.
func PackageName(cargoToml []byte) (string, error) {
	t, err := parseTOML(cargoToml)
	if err != nil {
		return "", fmt.Errorf("Cargo.toml: %v", err)
	}
	pkg, _ := t["package"].(table)
	name, _ := pkg["name"].(string)
	return name, nil
}
