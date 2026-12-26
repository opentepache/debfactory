package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/config"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/supply"
	"debfactory/internal/testutil"
)

const mitText = `MIT License

Copyright (c) 2024 Someone

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`

// TestDepsLicenses (FR-027, constitución IV 1.12.0): el gate de licencias de
// las dependencias falla cerrado y las excepciones valen solo para la
// dependencia declarada.
func TestDepsLicenses(t *testing.T) {
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := t.TempDir()
	put := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	put(filepath.Join(dir, "a-1-h", "License.TXT"), mitText)         // nombre sin distinguir mayúsculas
	put(filepath.Join(dir, "b-1-h", "LICENSES", "MIT.txt"), mitText) // REUSE
	put(filepath.Join(dir, "c-1-h", "COPYING"), "texto propio que nadie reconoce")
	put(filepath.Join(dir, "d-1-h", "build.zig"), "")
	put(filepath.Join(root, "packages", "p", "licenses", "d.txt"), mitText)
	deps := []lock.Dep{{Name: "a", Hash: "a-1-h"}, {Name: "b", Hash: "b-1-h"}, {Name: "c", Hash: "c-1-h"}, {Name: "d", Hash: "d-1-h"}}
	e := &Env{Root: root, Cfg: cfg}
	m := &manifest.Manifest{Name: "p"}
	_, err = e.depsLicenses(m, zigManager{}, dir, deps)
	if err == nil || !strings.Contains(err.Error(), "c: licencia no reconocida") ||
		strings.Contains(err.Error(), "d:") || strings.Contains(err.Error(), "a:") ||
		strings.Contains(err.Error(), "b:") {
		t.Fatalf("sin excepciones: %v", err)
	}
	m.LicenseExceptions = []manifest.LicenseException{
		{Dependency: "c", Licenses: []string{"MIT"}, Reason: "texto revisado a mano"},
		{Dependency: "d", Licenses: []string{"MIT"}, RepoFile: "licenses/d.txt", Reason: "upstream no lo incluye"},
	}
	if _, err := e.depsLicenses(m, zigManager{}, dir, deps); err != nil {
		t.Fatalf("con excepciones: %v", err)
	}
	m.LicenseExceptions = append(m.LicenseExceptions, manifest.LicenseException{Dependency: "zz", Licenses: []string{"MIT"}, Reason: "no existe aquí"})
	if _, err := e.depsLicenses(m, zigManager{}, dir, deps); err == nil || !strings.Contains(err.Error(), `"zz"`) {
		t.Fatalf("excepción sobrante: %v", err)
	}
}

// TestDepsLicensesGo (specs/013 US2): con el gestor go, el texto se busca en
// vendor/<ruta del módulo>; un módulo anidado no hereda la licencia de su
// padre; las excepciones se emparejan por ruta de módulo.
func TestDepsLicensesGo(t *testing.T) {
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	tree := t.TempDir()
	put := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	put(filepath.Join(tree, "example.com/a/LICENSE"), mitText)
	put(filepath.Join(tree, "example.com/a/a.go"), "package a\n")
	put(filepath.Join(tree, "example.com/a/sub/sub.go"), "package sub\n") // módulo anidado sin licencia
	put(filepath.Join(tree, "example.com/b/NOTICE"), "texto que el detector no reconoce\n")
	dep := func(n string) lock.Dep {
		return lock.Dep{Name: n, Version: "v1.0.0", URL: "u", Hash: "h1:" + n, SHA256: "s"}
	}
	e := &Env{Root: t.TempDir(), Cfg: cfg}
	m := &manifest.Manifest{Name: "p", Deps: &manifest.Deps{Manager: "go"}}

	byLic, err := e.depsLicenses(m, goManager{}, tree, []lock.Dep{dep("example.com/a")})
	if err != nil || len(byLic["MIT"]) != 1 || byLic["MIT"][0] != "example.com/a" {
		t.Fatalf("módulo con licencia: %v, %v", byLic, err)
	}
	byLic, err = e.depsLicenses(m, goManager{}, tree, []lock.Dep{dep("example.com/a"), dep("example.com/a/sub")})
	if err != nil || strings.Join(byLic[NoLicense], " ") != "example.com/a/sub" || len(byLic["MIT"]) != 1 {
		t.Errorf("módulo anidado sin licencia: %v, %v", byLic, err)
	}
	m.LicenseExceptions = []manifest.LicenseException{{Dependency: "example.com/b", Licenses: []string{"MPL-2.0"}, File: "NOTICE", Reason: "x"}}
	byLic, err = e.depsLicenses(m, goManager{}, tree, []lock.Dep{dep("example.com/b")})
	if err != nil || len(byLic["MPL-2.0"]) != 1 {
		t.Errorf("excepción por ruta de módulo: %v, %v", byLic, err)
	}
	m.LicenseExceptions = []manifest.LicenseException{{Dependency: "example.com/nope", Licenses: []string{"MPL-2.0"}, Reason: "x"}}
	_, err = e.depsLicenses(m, goManager{}, tree, []lock.Dep{dep("example.com/a")})
	if err == nil || !strings.Contains(err.Error(), `la dependencia "example.com/nope" no está entre las resueltas`) {
		t.Errorf("excepción sin módulo: %v", err)
	}
}

// TestDepsLicensesCargo (specs/014 US3, research D10): el texto se busca en
// el directorio de cada crate (con duplicados <n>-<v>); un crate de git sin
// texto toma el de la raíz de su repositorio; un crate con build.rs y C suma
// las licencias de sus subdirectorios.
func TestDepsLicensesCargo(t *testing.T) {
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	vendor, gitRoot := t.TempDir(), t.TempDir()
	put := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	bsd := "Copyright (c) 2020 X\n\nRedistribution and use in source and binary forms, with or without\nmodification, are permitted provided that the following conditions are met:\n\n" +
		"1. Redistributions of source code must retain the above copyright notice, this\n   list of conditions and the following disclaimer.\n\n" +
		"2. Redistributions in binary form must reproduce the above copyright notice,\n   this list of conditions and the following disclaimer in the documentation\n   and/or other materials provided with the distribution.\n\n" +
		"THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS \"AS IS\"\nAND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE\n" +
		"IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE\nDISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE\n" +
		"FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL\nDAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR\n" +
		"SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER\nCAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,\n" +
		"OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE\nOF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.\n"
	put(filepath.Join(vendor, "foo-0.1.0", "LICENSE-MIT"), mitText)
	put(filepath.Join(vendor, "foo", "COPYING"), "texto que nadie reconoce")
	put(filepath.Join(vendor, "gitdep", "src", "lib.rs"), "")
	put(filepath.Join(gitRoot, "LICENSE"), mitText)
	put(filepath.Join(vendor, "zstd-sys", "LICENSE"), mitText)
	put(filepath.Join(vendor, "zstd-sys", "build.rs"), "fn main() {}")
	put(filepath.Join(vendor, "zstd-sys", "zstd", "lib", "zstd.c"), "int x;")
	put(filepath.Join(vendor, "zstd-sys", "zstd", "LICENSE"), bsd)
	put(filepath.Join(vendor, "nolic", "src", "lib.rs"), "")
	// Sin licencia propia, la de su código C no le vale.
	put(filepath.Join(vendor, "csys", "build.rs"), "fn main() {}")
	put(filepath.Join(vendor, "csys", "libc", "x.c"), "int x;")
	put(filepath.Join(vendor, "csys", "libc", "COPYING"), mitText)
	commit := strings.Repeat("a", 40)
	mgr := &cargoManager{res: &supply.CargoResult{
		Dirs:     map[string]string{"foo 0.1.0": "foo-0.1.0", "foo 0.2.0": "foo", "gitdep 0.1.0": "gitdep", "zstd-sys 2.0.0": "zstd-sys", "nolic 1.0.0": "nolic", "csys 0.1.0": "csys"},
		GitRoots: map[string]string{commit: gitRoot}}}
	crate := func(n, v string) lock.Dep {
		return lock.Dep{Name: n, Version: v, Hash: "sha256:" + strings.Repeat("b", 64)}
	}
	deps := []lock.Dep{crate("foo", "0.1.0"), crate("foo", "0.2.0"), {Name: "gitdep", Version: "0.1.0", Hash: "git:" + commit},
		crate("nolic", "1.0.0"), crate("zstd-sys", "2.0.0"), crate("csys", "0.1.0")}
	e := &Env{Root: t.TempDir(), Cfg: cfg}
	m := &manifest.Manifest{Name: "p"}
	_, err = e.depsLicenses(m, mgr, vendor, deps)
	if err == nil || !strings.Contains(err.Error(), "foo: licencia no reconocida") ||
		strings.Contains(err.Error(), "nolic") || strings.Contains(err.Error(), "csys") ||
		strings.Contains(err.Error(), "gitdep") || strings.Contains(err.Error(), "zstd") {
		t.Fatalf("sin excepciones: %v", err)
	}
	// Sin archivo de licencia: aviso, no error; pero una licencia no admitida
	// dentro de su código C sí bloquea.
	some := []lock.Dep{crate("nolic", "1.0.0"), crate("csys", "0.1.0")}
	if lic, err := e.depsLicenses(m, mgr, vendor, some); err != nil || strings.Join(lic[NoLicense], " ") != "nolic csys" {
		t.Errorf("sin archivo de licencia: %v, %v", lic, err)
	}
	put(filepath.Join(vendor, "csys", "libc", "COPYING"), "All rights reserved; no redistribution.")
	if _, err := e.depsLicenses(m, mgr, vendor, some); err == nil || !strings.Contains(err.Error(), "csys: licencia no reconocida") {
		t.Errorf("código C con licencia no admitida: %v", err)
	}
	put(filepath.Join(e.Root, "packages", "p", "licenses", "nolic.txt"), mitText)
	put(filepath.Join(e.Root, "packages", "p", "licenses", "csys.txt"), mitText)
	m.LicenseExceptions = []manifest.LicenseException{
		{Dependency: "foo", Licenses: []string{"MIT"}, Reason: "texto revisado a mano"},
		{Dependency: "nolic", Licenses: []string{"MIT"}, RepoFile: "licenses/nolic.txt", Reason: "el crate no trae el texto"},
		{Dependency: "csys", Licenses: []string{"MIT"}, RepoFile: "licenses/csys.txt", Reason: "el crate no trae el texto"},
	}
	lic, err := e.depsLicenses(m, mgr, vendor, deps)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(lic["MIT"], ", "); got != "foo, gitdep (raíz del repositorio), nolic, zstd-sys, csys" {
		t.Errorf("MIT: %s", got)
	}
	if got := strings.Join(lic["BSD-2-Clause"], ", "); got != "zstd-sys" {
		t.Errorf("licencias: %v", lic)
	}
	m.LicenseExceptions = append(m.LicenseExceptions, manifest.LicenseException{Dependency: "fuera", Licenses: []string{"MIT"}, Reason: "fuera del cierre"})
	if _, err := e.depsLicenses(m, mgr, vendor, deps); err == nil || !strings.Contains(err.Error(), `"fuera"`) {
		t.Errorf("excepción fuera del cierre: %v", err)
	}
}

// TestUpstreamVendorLicenses (specs/013, research D4): el vendor/ que trae el
// fuente se redistribuye en el .orig y pasa el mismo gate, también en un
// subdirectorio.
func TestUpstreamVendorLicenses(t *testing.T) {
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	put := func(p, s string) {
		p = filepath.Join(src, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	e := &Env{Root: t.TempDir(), Cfg: cfg}
	m := &manifest.Manifest{Name: "p", Deps: &manifest.Deps{Manager: "go"}}
	lic := map[string][]string{"MIT": {"example.com/a"}}
	if err := e.upstreamVendorLicenses(m, src, lic); err != nil {
		t.Fatalf("fuente sin vendor/: %v", err)
	}
	put("vendor/modules.txt", "## workspace\n# example.com/a v1.0.0\n## explicit\nexample.com/a\n# example.com/l v0.0.0 => ./l\nexample.com/l\n")
	put("vendor/example.com/a/LICENSE", mitText)
	put("tools/vendor/modules.txt", "# example.com/b v1.0.0\nexample.com/b\n")
	put("tools/vendor/example.com/b/b.go", "package b\n")
	// Sin archivo de licencia: aviso; con un texto que nadie reconoce: error.
	if err := e.upstreamVendorLicenses(m, src, lic); err != nil || strings.Join(lic[NoLicense], " ") != "example.com/b" {
		t.Errorf("módulo sin licencia: %v, %v", lic, err)
	}
	put("tools/vendor/example.com/b/LICENSE", "All rights reserved; no redistribution.")
	err = e.upstreamVendorLicenses(m, src, lic)
	if err == nil || !strings.Contains(err.Error(), "tools/vendor/example.com/b: sin licencia reconocida") || strings.Contains(err.Error(), "example.com/a") {
		t.Errorf("módulo con licencia no reconocida: %v", err)
	}
	put("tools/vendor/example.com/b/LICENSE", mitText)
	if err := e.upstreamVendorLicenses(m, src, lic); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(lic["MIT"], ","); got != "example.com/a,example.com/b" {
		t.Errorf("MIT = %s", got)
	}
}
