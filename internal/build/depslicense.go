package build

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"debfactory/internal/gomod"
	"debfactory/internal/license"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
)

// NoLicense agrupa, en el resumen por licencia, las dependencias que no traen
// archivo de licencia.
const NoLicense = "sin archivo de licencia"

// licensePrefixes son los comienzos habituales del nombre del archivo de
// licencia (sin distinguir mayúsculas).
var licensePrefixes = []string{"license", "licence", "copying", "copyright", "unlicense", "ofl"}

// depsLicenses aplica el gate de licencias a cada dependencia del lenguaje
// incluida en el paquete fuente (FR-027, constitución IV): cada licencia
// detectada MUST estar en la allowlist o en la excepción del manifiesto para
// esa dependencia. Una dependencia sin archivo de licencia no hace fallar el
// paquete: queda en NoLicense como aviso (constitución IV 1.18.0). Con excepción, un texto
// que la detección no reconoce se acepta: la excepción lo declara y se revisa
// en la PR (y el contenido de la dependencia está fijado por su hash).
//
// Devuelve, por licencia SPDX, las dependencias que la tienen (para el
// informe de lock y el debian/copyright del mantenedor; specs/013 FR-008).
func (e *Env) depsLicenses(m *manifest.Manifest, mgr depsManager, dir string, deps []lock.Dep) (map[string][]string, error) {
	exc := map[string]manifest.LicenseException{}
	for _, x := range m.LicenseExceptions {
		if x.Dependency != "" {
			exc[x.Dependency] = x
		}
	}
	used := map[string]bool{}
	byLicense := map[string][]string{}
	var bad []string
	for _, d := range deps {
		name := d.Name
		if name == "" {
			name = d.Hash
		}
		x, hasExc := exc[d.Name]
		used[d.Name] = hasExc
		depDir := mgr.DepDir(dir, d)
		texts, err := e.depLicenseTexts(m, depDir, x)
		if err != nil {
			bad = append(bad, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		if cm, ok := mgr.(*cargoManager); ok && x.File == "" && x.RepoFile == "" {
			var fromRoot bool
			texts, fromRoot = cm.extraLicenseTexts(d, depDir, texts)
			if fromRoot {
				name += " (raíz del repositorio)"
			}
		}
		if len(texts) == 0 {
			byLicense[NoLicense] = append(byLicense[NoLicense], name)
			// Lo que sí trae licencia dentro (la biblioteca en C) sigue pasando el gate.
			if _, ok := mgr.(*cargoManager); ok && hasCCode(depDir) {
				texts = subLicenseTexts(depDir)
			}
			if len(texts) == 0 {
				continue
			}
		}
		var ids []string
		for _, t := range texts {
			ids = append(ids, license.Detect(t).IDs...)
		}
		if len(ids) == 0 && !hasExc {
			bad = append(bad, name+": licencia no reconocida (declárala en license_exceptions)")
			continue
		}
		if len(ids) == 0 {
			ids = x.Licenses
		}
		for _, id := range compactStrings(sortedCopy(ids)) {
			byLicense[id] = append(byLicense[id], name)
		}
		for _, id := range ids {
			if e.Cfg.LicenseAllowed(id) || license.Matches(id, e.Cfg.Licenses) || license.Matches(id, x.Licenses) {
				continue
			}
			bad = append(bad, fmt.Sprintf("%s: %s no está en la allowlist ni en una excepción del paquete", name, id))
		}
	}
	for dep := range exc {
		if !used[dep] {
			bad = append(bad, fmt.Sprintf("license_exceptions: la dependencia %q no está entre las resueltas", dep))
		}
	}
	for id, l := range byLicense {
		// Un crate en dos versiones sale una vez; el orden es el de las deps.
		byLicense[id] = slices.Compact(l)
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		bad = compactStrings(bad)
		return nil, fmt.Errorf("licencias de las dependencias: %s", strings.Join(bad, "; "))
	}
	return byLicense, nil
}

func sortedCopy(s []string) []string {
	c := append([]string(nil), s...)
	sort.Strings(c)
	return c
}

// depLicenseTexts devuelve los textos de licencia de una dependencia: el que
// indica la excepción (file dentro de la dependencia o repo_file en
// packages/<p>/) o, si no, los archivos de licencia de su raíz y de LICENSES/.
func (e *Env) depLicenseTexts(m *manifest.Manifest, dir string, x manifest.LicenseException) ([][]byte, error) {
	switch {
	case x.File != "":
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(x.File)))
		if err != nil {
			return nil, fmt.Errorf("license_exceptions.file: %v", err)
		}
		return [][]byte{b}, nil
	case x.RepoFile != "":
		b, err := os.ReadFile(filepath.Join(e.Root, "packages", m.Name, filepath.FromSlash(x.RepoFile)))
		if err != nil {
			return nil, fmt.Errorf("license_exceptions.repo_file: %v", err)
		}
		return [][]byte{b}, nil
	}
	var out [][]byte
	read := func(d string, all bool) {
		ents, _ := os.ReadDir(d)
		for _, en := range ents {
			n := strings.ToLower(en.Name())
			if !en.Type().IsRegular() || strings.HasPrefix(n, "._") {
				continue
			}
			if !all && !hasAnyPrefix(n, licensePrefixes) {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(d, en.Name())); err == nil {
				out = append(out, b)
			}
		}
	}
	read(dir, false)
	read(filepath.Join(dir, "LICENSES"), true)
	return out, nil
}

func hasAnyPrefix(s string, ps []string) bool {
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func compactStrings(s []string) []string {
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// extraLicenseTexts completa los textos de licencia de un crate (specs/014,
// research D10): un crate de git sin texto propio toma el de la raíz de su
// repositorio en el mismo commit (fromRoot), y un crate con build.rs y
// código C o C++ suma los textos de licencia de sus subdirectorios, que
// suelen ser los de la biblioteca que compila.
func (c *cargoManager) extraLicenseTexts(d lock.Dep, dir string, texts [][]byte) ([][]byte, bool) {
	fromRoot := false
	if commit, ok := strings.CutPrefix(d.Hash, "git:"); ok && len(texts) == 0 && c.res != nil {
		if root := c.res.GitRoots[commit]; root != "" {
			texts = append(texts, licenseFiles(root)...)
			texts = append(texts, readAll(filepath.Join(root, "LICENSES"))...)
			fromRoot = len(texts) > 0
		}
	}
	// Solo si el crate ya tiene texto propio: la licencia de la biblioteca en
	// C no dice nada de la del código Rust del crate.
	if len(texts) > 0 && hasCCode(dir) {
		texts = append(texts, subLicenseTexts(dir)...)
	}
	return texts, fromRoot
}

// subLicenseTexts son los textos de licencia de los subdirectorios de dir.
func subLicenseTexts(dir string) [][]byte {
	var out [][]byte
	_ = filepath.WalkDir(dir, func(p string, en os.DirEntry, err error) error {
		if err != nil || !en.IsDir() || p == dir {
			return err
		}
		out = append(out, licenseFiles(p)...)
		return nil
	})
	return out
}

// licenseFiles son los textos de los archivos de licencia de un directorio
// (sin recorrer subdirectorios).
func licenseFiles(dir string) [][]byte {
	var out [][]byte
	ents, _ := os.ReadDir(dir)
	for _, en := range ents {
		n := strings.ToLower(en.Name())
		if en.Type().IsRegular() && !strings.HasPrefix(n, "._") && hasAnyPrefix(n, licensePrefixes) {
			if b, err := os.ReadFile(filepath.Join(dir, en.Name())); err == nil {
				out = append(out, b)
			}
		}
	}
	return out
}

// readAll son los textos de todos los archivos regulares de un directorio.
func readAll(dir string) [][]byte {
	var out [][]byte
	ents, _ := os.ReadDir(dir)
	for _, en := range ents {
		if en.Type().IsRegular() {
			if b, err := os.ReadFile(filepath.Join(dir, en.Name())); err == nil {
				out = append(out, b)
			}
		}
	}
	return out
}

// hasCCode: el crate tiene build.rs y archivos de C o C++.
func hasCCode(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "build.rs")); err != nil {
		return false
	}
	found := false
	_ = filepath.WalkDir(dir, func(p string, en os.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipAll
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".c", ".cc", ".cpp", ".cxx", ".h", ".hpp":
			found = !en.IsDir()
		}
		return nil
	})
	return found
}

// upstreamVendorLicenses pasa el gate de licencias a los módulos de los
// vendor/ que ya trae el fuente de Go, en la raíz o en un subdirectorio. No
// se compilan (el componente sustituye al de la raíz), pero se redistribuyen
// dentro del .orig (constitución IV; specs/013, research D4). Los suma a
// byLicense.
func (e *Env) upstreamVendorLicenses(m *manifest.Manifest, src string, byLicense map[string][]string) error {
	exc := map[string]manifest.LicenseException{}
	for _, x := range m.LicenseExceptions {
		if x.Dependency != "" {
			exc[x.Dependency] = x
		}
	}
	var bad []string
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dir := filepath.Dir(p)
		if !d.Type().IsRegular() || d.Name() != "modules.txt" || filepath.Base(dir) != "vendor" {
			return nil
		}
		rel, _ := filepath.Rel(src, dir)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		mods, err := gomod.ParseModulesTxt(data)
		if err != nil {
			return fmt.Errorf("%s: %v", rel, err)
		}
		for _, mod := range mods {
			if mod.Local() {
				continue
			}
			name := filepath.ToSlash(filepath.Join(rel, mod.Path))
			x, hasExc := exc[mod.Path]
			texts, err := e.depLicenseTexts(m, filepath.Join(dir, filepath.FromSlash(mod.Path)), x)
			if err != nil {
				bad = append(bad, fmt.Sprintf("%s: %v", name, err))
				continue
			}
			var ids []string
			for _, t := range texts {
				ids = append(ids, license.Detect(t).IDs...)
			}
			if len(texts) > 0 && len(ids) == 0 && hasExc {
				ids = x.Licenses
			}
			if len(texts) == 0 {
				if !slices.Contains(byLicense[NoLicense], mod.Path) {
					byLicense[NoLicense] = append(byLicense[NoLicense], mod.Path)
				}
				continue
			}
			if len(ids) == 0 {
				bad = append(bad, name+": sin licencia reconocida")
			}
			for _, id := range compactStrings(sortedCopy(ids)) {
				if !e.Cfg.LicenseAllowed(id) && !license.Matches(id, e.Cfg.Licenses) && !license.Matches(id, x.Licenses) {
					bad = append(bad, fmt.Sprintf("%s: %s no está en la allowlist ni en una excepción del paquete", name, id))
				}
				if !slices.Contains(byLicense[id], mod.Path) {
					byLicense[id] = append(byLicense[id], mod.Path)
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return fmt.Errorf("licencias del vendor/ que trae el fuente: %s", strings.Join(compactStrings(bad), "; "))
	}
	return nil
}
