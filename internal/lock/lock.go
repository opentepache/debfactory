// Package lock lee y escribe packages/<name>.lock.yaml: los hashes verificados
// de cada versión (constitución III). Solo lo escribe `debfactory lock`.
package lock

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const header = "# Generado por `debfactory lock`; no se edita a mano. Se revisa en el diff de git.\n"

// File es el lockfile de un paquete.
type File struct {
	Schema   int               `yaml:"schema"`
	Versions map[string]*Entry `yaml:"versions"`
}

// Entry son los hashes de una versión upstream.
type Entry struct {
	SourceDateEpoch int64             `yaml:"source_date_epoch"`
	LicenseSHA256   string            `yaml:"license_sha256"`
	ChecksumsSHA256 string            `yaml:"checksums_sha256,omitempty"`
	Artifacts       map[string]string `yaml:"artifacts,omitempty"`
	// SourceSHA256 es el hash del tarball del código fuente de un paquete de
	// nivel 2 (specs/008-source-builds, data-model §1).
	SourceSHA256 string `yaml:"source_sha256,omitempty"`

	// Fase 009 (specs/009-hosted-hardened-builds, data-model §2).
	TagArchiveSHA256 string            `yaml:"tag_archive_sha256,omitempty"` // archivo del tag de git
	ExtraFiles       map[string]string `yaml:"extra_files,omitempty"`        // ruta -> sha256
	Toolchain        map[string]string `yaml:"toolchain,omitempty"`          // arch -> sha256
	// ToolchainComponents son los componentes extra del toolchain de Rust
	// (p. ej. rust-std de wasm32-wasip1): URL -> sha256 (specs/014, research D1).
	ToolchainComponents map[string]string `yaml:"toolchain_components,omitempty"`
	Deps                []Dep             `yaml:"deps,omitempty"`           // ordenadas por hash
	ZigdepsSHA256       string            `yaml:"zigdeps_sha256,omitempty"` // componente .orig-zigdeps
	// VendorSHA256 es el componente .orig-vendor de un paquete con
	// deps.manager: go (specs/013, research D5); excluyente con zigdeps.
	VendorSHA256 string `yaml:"vendor_sha256,omitempty"`
	// VendorDir es el directorio y el nombre de ese componente cuando no es
	// vendor: cargo-vendor si el fuente de Rust ya usa vendor/ (specs/017, D1).
	VendorDir string `yaml:"vendor_dir,omitempty"`
	// Provenance: URL -> "verified" para los archivos con procedencia de
	// upstream verificada, SLSA o release de GitHub (specs/009, FR-016); un
	// build no la puede perder.
	Provenance map[string]string `yaml:"provenance,omitempty"`
	Signatures map[string]string `yaml:"signatures,omitempty"` // URL de la firma -> sha256
}

// Dep es una dependencia del gestor de paquetes del lenguaje: su URL, el hash
// que declara upstream y un sha256 propio. En Zig, el sha256 es el del árbol
// extraído (tar determinista); en Go, el del .zip del módulo (specs/013). Un
// módulo de Go reemplazado por un directorio del fuente no tiene url, hash ni
// sha256: viene del fuente ya comparado contra el tag.
type Dep struct {
	// Name es el nombre en build.zig.zon (el primero visto) o la ruta del
	// módulo de Go.
	Name    string `yaml:"name"`
	Version string `yaml:"version,omitempty"` // versión del módulo de Go
	URL     string `yaml:"url,omitempty"`
	Hash    string `yaml:"hash,omitempty"`
	SHA256  string `yaml:"sha256,omitempty"`
}

// Local indica una dependencia sin descarga (reemplazo local de Go).
func (d Dep) Local() bool { return d.URL == "" && d.Hash == "" && d.SHA256 == "" }

// Components devuelve los componentes del paquete fuente con su sha256:
// zigdeps (Zig), vendor (Go y Rust) o cargo-vendor (Rust), o ninguno.
func (e *Entry) Components() map[string]string {
	out := map[string]string{}
	if e.ZigdepsSHA256 != "" {
		out["zigdeps"] = e.ZigdepsSHA256
	}
	if e.VendorSHA256 != "" {
		dir := "vendor"
		if e.VendorDir != "" {
			dir = e.VendorDir
		}
		out[dir] = e.VendorSHA256
	}
	return out
}

// Path devuelve la ruta relativa del lockfile de un paquete.
func Path(name string) string { return filepath.Join("packages", name+".lock.yaml") }

// DirPath es la ruta del lockfile en la ubicación autocontenida (specs/009,
// research D21): packages/<name>/<name>.lock.yaml.
func DirPath(name string) string { return filepath.Join("packages", name, name+".lock.yaml") }

// PathIn devuelve la ruta del lockfile bajo root: la autocontenida si el
// paquete usa esa ubicación (existe su carpeta con el manifiesto o el
// lockfile) y si no la anterior.
func PathIn(root, name string) string {
	for _, p := range []string{DirPath(name), filepath.Join("packages", name, name+".yaml")} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			return DirPath(name)
		}
	}
	return Path(name)
}

// Read lee el lockfile del paquete bajo root. Si no existe, devuelve uno vacío.
func Read(root, name string) (*File, error) {
	rel := PathIn(root, name)
	data, err := os.ReadFile(filepath.Join(root, rel))
	if errors.Is(err, os.ErrNotExist) {
		return &File{Schema: 1, Versions: map[string]*Entry{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(data, rel)
}

// Parse decodifica y valida el contenido de un lockfile; rel solo se usa para
// los mensajes. El detector de versiones lo usa con el lockfile de la rama de
// un PR (git show).
func Parse(data []byte, rel string) (*File, error) {
	var f File
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %v", rel, err)
	}
	if f.Schema != 1 {
		return nil, fmt.Errorf("%s: schema: debe ser 1", rel)
	}
	if f.Versions == nil {
		f.Versions = map[string]*Entry{}
	}
	for v, e := range f.Versions {
		if e == nil {
			return nil, fmt.Errorf("%s: versions.%s: entrada vacía", rel, v)
		}
		if err := e.wellFormed(); err != nil {
			return nil, fmt.Errorf("%s: versions.%s.%v", rel, v, err)
		}
	}
	return &f, nil
}

// Write guarda el lockfile de forma determinista (claves ordenadas) y atómica.
func (f *File) Write(root, name string) error {
	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(f); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	path := filepath.Join(root, PathIn(root, name))
	tmp, err := os.CreateTemp(filepath.Dir(path), ".lock-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Validate comprueba que la entrada está bien formada (la misma regla que
// Read aplica a cada versión).
func (e *Entry) Validate() error { return e.wellFormed() }

func (e *Entry) wellFormed() error {
	if e.SourceDateEpoch <= 0 {
		return errors.New("source_date_epoch: debe ser positivo")
	}
	if !hex64.MatchString(e.LicenseSHA256) {
		return errors.New("license_sha256: no es un sha256")
	}
	if e.ChecksumsSHA256 != "" && !hex64.MatchString(e.ChecksumsSHA256) {
		return errors.New("checksums_sha256: no es un sha256")
	}
	if e.SourceSHA256 != "" && !hex64.MatchString(e.SourceSHA256) {
		return errors.New("source_sha256: no es un sha256")
	}
	for _, f := range []struct{ name, v string }{{"tag_archive_sha256", e.TagArchiveSHA256}, {"zigdeps_sha256", e.ZigdepsSHA256}, {"vendor_sha256", e.VendorSHA256}} {
		if f.v != "" && !hex64.MatchString(f.v) {
			return fmt.Errorf("%s: no es un sha256", f.name)
		}
	}
	if e.ZigdepsSHA256 != "" && e.VendorSHA256 != "" {
		return errors.New("vendor_sha256: excluyente con zigdeps_sha256")
	}
	if e.VendorDir != "" && (e.VendorDir != "cargo-vendor" || e.VendorSHA256 == "") {
		return fmt.Errorf("vendor_dir: valor %q (solo \"cargo-vendor\", junto a vendor_sha256)", e.VendorDir)
	}
	for k, v := range e.ExtraFiles {
		if !hex64.MatchString(v) {
			return fmt.Errorf("extra_files.%s: no es un sha256", k)
		}
	}
	for k, v := range e.Signatures {
		if !hex64.MatchString(v) {
			return fmt.Errorf("signatures.%s: no es un sha256", k)
		}
	}
	for k, v := range e.Provenance {
		if v != "verified" {
			return fmt.Errorf("provenance.%s: valor %q (solo \"verified\")", k, v)
		}
	}
	for k, v := range e.Toolchain {
		if !hex64.MatchString(v) {
			return fmt.Errorf("toolchain.%s: no es un sha256", k)
		}
	}
	for k, v := range e.ToolchainComponents {
		if !hex64.MatchString(v) {
			return fmt.Errorf("toolchain_components.%s: no es un sha256", k)
		}
	}
	if cargoDeps(e.Deps) {
		return cargoOrder(e.Deps)
	}
	prev, prevLocal, local := "", "", false
	for i, d := range e.Deps {
		if d.Local() {
			// Reemplazos locales de Go: al final, por nombre.
			if d.Name == "" || (local && d.Name <= prevLocal) {
				return fmt.Errorf("deps[%d]: los reemplazos locales van al final, ordenados por nombre y sin repetir", i)
			}
			local, prevLocal = true, d.Name
			continue
		}
		switch {
		case local:
			return fmt.Errorf("deps[%d]: los reemplazos locales van al final", i)
		case d.URL == "" || d.Hash == "":
			return fmt.Errorf("deps[%d]: url y hash son obligatorios", i)
		case !hex64.MatchString(d.SHA256):
			return fmt.Errorf("deps[%d].sha256: no es un sha256", i)
		case d.Hash <= prev:
			return fmt.Errorf("deps[%d]: deben ir ordenadas por hash y sin repetir", i)
		}
		prev = d.Hash
	}
	for arch, h := range e.Artifacts {
		if !hex64.MatchString(h) {
			return fmt.Errorf("artifacts.%s: no es un sha256", arch)
		}
	}
	return nil
}

// cargoDeps indica dependencias de cargo: todos los hashes empiezan por
// sha256: (crates.io) o git: (commit) (specs/014, research D6).
func cargoDeps(deps []Dep) bool {
	if len(deps) == 0 {
		return false
	}
	for _, d := range deps {
		if !strings.HasPrefix(d.Hash, "sha256:") && !strings.HasPrefix(d.Hash, "git:") {
			return false
		}
	}
	return true
}

// cargoOrder exige crates completos y en orden estricto por (nombre, versión).
func cargoOrder(deps []Dep) error {
	for i, d := range deps {
		switch {
		case d.Name == "" || d.Version == "" || d.URL == "":
			return fmt.Errorf("deps[%d]: name, version y url son obligatorios", i)
		case !hex64.MatchString(d.SHA256):
			return fmt.Errorf("deps[%d].sha256: no es un sha256", i)
		}
		if i > 0 {
			p := deps[i-1]
			if d.Name < p.Name || d.Name == p.Name && d.Version <= p.Version {
				return fmt.Errorf("deps[%d]: los crates van ordenados por nombre y versión, sin repetir", i)
			}
		}
	}
	return nil
}

// Complete comprueba que la entrada sirve para construir: hash de cada
// arquitectura y checksums_sha256 si el manifiesto declara checksums.
func (e *Entry) Complete(arches []string, needChecksums bool) error {
	for _, a := range arches {
		if e.Artifacts[a] == "" {
			return fmt.Errorf("falta artifacts.%s", a)
		}
	}
	if needChecksums && e.ChecksumsSHA256 == "" {
		return errors.New("falta checksums_sha256 (el manifiesto declara checksums)")
	}
	return nil
}

// CompleteSource comprueba que la entrada sirve para compilar un paquete de
// nivel 2: hash del tarball del código fuente.
func (e *Entry) CompleteSource() error {
	if e.SourceSHA256 == "" {
		return errors.New("falta source_sha256")
	}
	return nil
}

// Equal indica si dos entradas tienen los mismos hashes y fecha.
func (e *Entry) Equal(o *Entry) bool {
	if e.SourceDateEpoch != o.SourceDateEpoch || e.LicenseSHA256 != o.LicenseSHA256 ||
		e.ChecksumsSHA256 != o.ChecksumsSHA256 || e.SourceSHA256 != o.SourceSHA256 ||
		e.TagArchiveSHA256 != o.TagArchiveSHA256 || e.ZigdepsSHA256 != o.ZigdepsSHA256 || e.VendorSHA256 != o.VendorSHA256 ||
		!maps.Equal(e.ExtraFiles, o.ExtraFiles) || !maps.Equal(e.Toolchain, o.Toolchain) ||
		!maps.Equal(e.ToolchainComponents, o.ToolchainComponents) ||
		!maps.Equal(e.Signatures, o.Signatures) ||
		!maps.Equal(e.Provenance, o.Provenance) ||
		!slices.Equal(e.Deps, o.Deps) || len(e.Artifacts) != len(o.Artifacts) {
		return false
	}
	for k, v := range e.Artifacts {
		if o.Artifacts[k] != v {
			return false
		}
	}
	return true
}
