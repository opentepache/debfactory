package ci

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/manifest"
	"debfactory/internal/testutil"
)

// TestBuildMatrix (specs/009, T024): nivel 1 por arquitectura, nivel 2 por
// suite × arquitectura × variante con un job de fuente, pruebas por suite ×
// arquitectura, runners estándar, exclusiones y ampliaciones.
func TestBuildMatrix(t *testing.T) {
	cfg := testConfig(t)
	root := fixtureRoot(t)
	l2 := filepath.Join(testutil.RepoRoot(), "testdata", "fixtures", "level2")
	for _, f := range []string{"tepache-hello.yaml", "tepache-hello.lock.yaml", "tepache-hello"} {
		if out, err := exec.Command("cp", "-a", filepath.Join(l2, f), filepath.Join(root, "packages")).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	editFile(t, filepath.Join(root, "packages/buf/buf.yaml"), "upstream:", "exclude:\n  arches:\n    arm64: no cabe en el runner estandar\nupstream:")
	p := &Plan{
		Publish: []AffectedPackage{{Package: "buf", Version: "1.75.0-0~tepache1"}, {Package: "tepache-hello", Version: "1.0.0-0~tepache1"}},
		Extend:  []AffectedPackage{{Package: "bob", Version: "4.1.6-0~tepache1", Reason: Extend, Suites: []string{"forky"}}},
	}
	mx, err := BuildMatrix(root, cfg, p)
	if err != nil {
		t.Fatal(err)
	}
	th, err := manifest.Validate(root, cfg, "tepache-hello")
	if err != nil {
		t.Fatal(err)
	}
	l2Suites := 0 // suites de la configuración que tepache-hello no excluye
	for _, s := range cfg.Suites {
		if _, ex := th.Exclude.Suites[s.Name]; !ex {
			l2Suites++
		}
	}
	if len(mx.L1Build) != 1 || mx.L1Build[0].Arch != "amd64" || mx.L1Build[0].Runner != "ubuntu-24.04" {
		t.Errorf("l1_build = %+v (buf excluye arm64; bob es una ampliación a una suite y no se compila)", mx.L1Build)
	}
	if len(mx.L2Source) != 1 || mx.L2Source[0].Package != "tepache-hello" {
		t.Errorf("l2_source = %+v", mx.L2Source)
	}
	if len(mx.L2Build) != l2Suites*2*2 {
		t.Errorf("l2_build = %d, se esperaban %d", len(mx.L2Build), l2Suites*2*2)
	}
	variants := map[string]int{}
	for _, e := range mx.L2Build {
		if e.Variant == nil || (e.Arch == "arm64") != (e.Runner == "ubuntu-24.04-arm") {
			t.Errorf("l2_build %+v", e)
			continue
		}
		variants[e.Suite+"/"+e.Arch] += 1 << *e.Variant
	}
	for k, v := range variants {
		if v != 3 {
			t.Errorf("%s: faltan variantes (%d)", k, v)
		}
	}
	tests := map[string]int{}
	for _, e := range mx.Test {
		tests[e.Package]++
		if e.Package == "buf" && e.Arch == "arm64" {
			t.Errorf("se prueba una arquitectura excluida: %+v", e)
		}
		if e.Package == "bob" && (e.Suite != "forky" || !e.Published) {
			t.Errorf("la ampliación de bob solo prueba forky con el .deb publicado: %+v", e)
		}
	}
	if tests["bob"] != 2 || tests["buf"] != len(cfg.Suites) || tests["tepache-hello"] != l2Suites*2 {
		t.Errorf("test = %v", tests)
	}
	var out bytes.Buffer
	if err := writeMatrix(&out, mx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), `packages=["buf","tepache-hello","bob"]`) || !strings.Contains(out.String(), "\nl2_source=[{") {
		t.Errorf("salida:\n%s", out.String())
	}
	empty, _ := BuildMatrix(root, cfg, &Plan{})
	out.Reset()
	writeMatrix(&out, empty)
	if !strings.Contains(out.String(), "l1_build=[]\n") {
		t.Errorf("listas vacías:\n%s", out.String())
	}
}

// TestBuildMatrixExtend (specs/010, T005): una ampliación solo trae sus
// combinaciones nuevas; en nivel 1, las suites nuevas de una arquitectura
// publicada prueban el .deb publicado y solo las arquitecturas nuevas se
// compilan.
func TestBuildMatrixExtend(t *testing.T) {
	cfg := testConfig(t)
	root := fixtureRoot(t)
	l2 := filepath.Join(testutil.RepoRoot(), "testdata", "fixtures", "level2")
	for _, f := range []string{"tepache-hello.yaml", "tepache-hello.lock.yaml", "tepache-hello"} {
		if out, err := exec.Command("cp", "-a", filepath.Join(l2, f), filepath.Join(root, "packages")).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	th, err := manifest.Validate(root, cfg, "tepache-hello")
	if err != nil {
		t.Fatal(err)
	}
	var thSuites []string // suites que tepache-hello no excluye
	for _, s := range cfg.Suites {
		if _, ex := th.Exclude.Suites[s.Name]; !ex {
			thSuites = append(thSuites, s.Name)
		}
	}
	newSuite := thSuites[len(thSuites)-1]
	l2v, l1v := th.DebVersion(), "4.1.6-0~tepache1"
	key := func(e MatrixEntry) string { return e.Suite + "/" + e.Arch }
	keys := func(es []MatrixEntry) []string {
		var out []string
		for _, e := range es {
			out = append(out, key(e))
		}
		return out
	}
	cases := []struct {
		name                    string
		ext                     AffectedPackage
		publish                 []AffectedPackage
		l2Build, tests, l1Build []string
		srcSuites               []string
		published               bool
	}{
		{name: "nivel 2 por suite",
			ext:     AffectedPackage{Package: "tepache-hello", Version: l2v, Reason: Extend, Suites: []string{newSuite}},
			l2Build: []string{newSuite + "/amd64", newSuite + "/arm64"}, tests: []string{newSuite + "/amd64", newSuite + "/arm64"},
			srcSuites: []string{newSuite}},
		{name: "nivel 2 por arquitectura",
			ext: AffectedPackage{Package: "tepache-hello", Version: l2v, Reason: Extend, Arches: []string{"arm64"}},
			l2Build: func() (o []string) {
				for _, s := range thSuites {
					o = append(o, s+"/arm64")
				}
				return
			}(),
			srcSuites: thSuites},
		{name: "nivel 2 suite y arquitectura a la vez",
			ext: AffectedPackage{Package: "tepache-hello", Version: l2v, Reason: Extend, Suites: []string{newSuite}, Arches: []string{"arm64"}},
			l2Build: func() (o []string) {
				o = append(o, newSuite+"/amd64")
				for _, s := range thSuites {
					o = append(o, s+"/arm64")
				}
				return
			}(),
			srcSuites: thSuites},
		{name: "nivel 1 por suite",
			ext:   AffectedPackage{Package: "bob", Version: l1v, Reason: Extend, Suites: []string{"forky"}},
			tests: []string{"forky/amd64", "forky/arm64"}, published: true},
		{name: "nivel 1 por arquitectura",
			ext:     AffectedPackage{Package: "bob", Version: l1v, Reason: Extend, Arches: []string{"arm64"}},
			l1Build: []string{"/arm64"}},
		{name: "versión nueva y ampliación del mismo paquete: solo la versión nueva",
			ext:     AffectedPackage{Package: "bob", Version: "4.1.5-0~tepache1", Reason: Extend, Suites: []string{"forky"}},
			publish: []AffectedPackage{{Package: "bob", Version: l1v, Reason: NewVersion}},
			l1Build: []string{"/amd64", "/arm64"}},
	}
	for _, c := range cases {
		mx, err := BuildMatrix(root, cfg, &Plan{Publish: c.publish, Extend: []AffectedPackage{c.ext}})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.l2Build != nil {
			got := map[string]int{}
			for _, e := range mx.L2Build {
				got[key(e)]++
			}
			if len(got) != len(c.l2Build) {
				t.Errorf("%s: l2_build = %v, se esperaba %v", c.name, keys(mx.L2Build), c.l2Build)
			}
			for _, k := range c.l2Build {
				if got[k] != 2 {
					t.Errorf("%s: %s tiene %d variantes", c.name, k, got[k])
				}
			}
			if len(mx.L2Source) != 1 || strings.Join(mx.L2Source[0].Suites, " ") != strings.Join(c.srcSuites, " ") {
				t.Errorf("%s: l2_source = %+v, se esperaban las suites %v", c.name, mx.L2Source, c.srcSuites)
			}
			if len(mx.Test) != len(c.l2Build) {
				t.Errorf("%s: test = %v", c.name, keys(mx.Test))
			}
		}
		if c.tests != nil && strings.Join(keys(mx.Test), " ") != strings.Join(c.tests, " ") {
			t.Errorf("%s: test = %v, se esperaba %v", c.name, keys(mx.Test), c.tests)
		}
		if strings.Join(keys(mx.L1Build), " ") != strings.Join(c.l1Build, " ") {
			t.Errorf("%s: l1_build = %v, se esperaba %v", c.name, keys(mx.L1Build), c.l1Build)
		}
		for _, e := range mx.Test {
			if e.Published != c.published {
				t.Errorf("%s: %+v (published %v)", c.name, e, c.published)
			}
		}
	}
	// Una suite publicada que salió de la configuración no entra en la
	// matriz de una ampliación por arquitectura (reglas de retiro de la 007).
	bob, err := manifest.Validate(root, cfg, "bob")
	if err != nil {
		t.Fatal(err)
	}
	gone := -1 // primera suite que bob no excluye: sale de la configuración
	for i, s := range cfg.Suites {
		if _, ex := bob.Exclude.Suites[s.Name]; !ex {
			gone = i
			break
		}
	}
	short := *cfg
	short.Suites = append(slices.Clone(cfg.Suites[:gone]), cfg.Suites[gone+1:]...)
	mx, err := BuildMatrix(root, &short, &Plan{Extend: []AffectedPackage{{Package: "bob", Version: l1v, Reason: Extend, Arches: []string{"arm64"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range mx.Test {
		if e.Suite == cfg.Suites[gone].Name {
			t.Errorf("se prueba una suite fuera de la configuración: %+v", e)
		}
	}
}

// TestExtendLines (specs/010, T014): la línea del plan de cada ampliación
// dice qué se agrega y cuántas compilaciones y pruebas corren en GitHub.
func TestExtendLines(t *testing.T) {
	cfg := testConfig(t)
	root := fixtureRoot(t)
	l2 := filepath.Join(testutil.RepoRoot(), "testdata", "fixtures", "level2")
	for _, f := range []string{"tepache-hello.yaml", "tepache-hello.lock.yaml", "tepache-hello"} {
		if out, err := exec.Command("cp", "-a", filepath.Join(l2, f), filepath.Join(root, "packages")).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	p := &Plan{Extend: []AffectedPackage{
		{Package: "tepache-hello", Version: "1.0.0-0~tepache1", Reason: Extend, Suites: []string{"noble"}},
		{Package: "bob", Version: "4.3.0-0~tepache1", Reason: Extend, Arches: []string{"arm64"}},
	}}
	got := strings.Join(ExtendLines(root, cfg, p), "\n")
	for _, want := range []string{
		"ampliar: tepache-hello 1.0.0-0~tepache1 + suite noble (amd64 arm64): 4 compilaciones, 2 pruebas",
		"ampliar: bob 4.3.0-0~tepache1 + arquitectura arm64: 1 compilaciones, 5 pruebas",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en:\n%s", want, got)
		}
	}
}
