package site

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"debfactory/internal/config"
	"debfactory/internal/repo"
	"debfactory/internal/testutil"
)

// fixture es un proyecto de prueba: la configuración y los manifiestos de
// testdata/project (copiados para poder modificarlos), su estado con una
// versión anterior de bob, y la generación que ese estado describe.
type fixture struct {
	cfg  *config.Config
	root string
	st   *repo.State
	gen  *repo.GenInfo
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	src := testutil.ProjectRoot()
	root := t.TempDir()
	for _, dir := range []string{"config", "packages"} {
		// Copia recursiva: cada paquete vive en packages/<p>/ (specs/009).
		err := filepath.WalkDir(filepath.Join(src, dir), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			if d.IsDir() {
				return os.MkdirAll(filepath.Join(root, rel), 0o755)
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(root, rel), data, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	st, err := repo.ReadState(src)
	if err != nil {
		t.Fatal(err)
	}
	// Los paquetes ya están ampliados a forky (specs/007), que va después de
	// trixie en la configuración.
	for name, versions := range st.Packages {
		for i := range versions {
			var suites []string
			for _, su := range versions[i].Suites {
				suites = append(suites, su)
				if su == "trixie" {
					suites = append(suites, "forky")
				}
			}
			st.Packages[name][i].Suites = suites
		}
	}
	old := st.Packages["bob"][0]
	old.Version = "4.2.1-0~tepache1"
	old.Published = time.Date(2026, 10, 2, 23, 30, 0, 0, time.FixedZone("CST", -6*3600))
	st.Packages["bob"] = append(st.Packages["bob"], old)
	f := &fixture{cfg: cfg, root: root, st: st}
	f.sync(t)
	return f
}

// sync recalcula la generación tras modificar el estado.
func (f *fixture) sync(t *testing.T) {
	t.Helper()
	sha, err := f.st.SHA256()
	if err != nil {
		t.Fatal(err)
	}
	f.gen = &repo.GenInfo{Name: "gen-1", Serial: f.st.Serial, StateSHA256: sha}
}

func (f *fixture) load(t *testing.T) *Model {
	t.Helper()
	m, err := Load(f.cfg, f.root, f.st, f.gen, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// genDir escribe los índices Packages que corresponden al modelo.
func genDir(t *testing.T, m *Model) string {
	t.Helper()
	dir := t.TempDir()
	for _, s := range m.Repo.Suites {
		for _, a := range m.Repo.Architectures {
			var b strings.Builder
			for _, p := range m.Packages {
				for _, v := range p.Versions {
					if contains(v.Suites, s.Name) && contains(v.Architectures, a) {
						fmt.Fprintf(&b, "Package: %s\nVersion: %s\nArchitecture: %s\n\n", p.Name, v.SuiteVersion(s.Name), a)
					}
				}
			}
			p := filepath.Join(dir, "dists", s.Name, m.Repo.Component, "binary-"+a, "Packages")
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// addLevel2 publica en el estado del fixture el paquete de prueba de nivel 2
// en bookworm y trixie, con su manifiesto.
func (f *fixture) addLevel2(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile("../../testdata/fixtures/level2/tepache-hello.yaml")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(f.root, "packages", "tepache-hello.yaml"), data, 0o644)
	h := strings.Repeat("a", 64)
	b := func(v string) repo.Build {
		return repo.Build{Version: v, DSC: h, DebianTar: h, Debs: map[string]string{"amd64": h, "arm64": h},
			Buildinfo: map[string]string{"amd64": h, "arm64": h}}
	}
	f.st.Packages["tepache-hello"] = []repo.Published{{Version: "1.0.0-0~tepache1", Level: 2,
		Published: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), Suites: []string{"bookworm", "trixie"},
		Orig:   &repo.Orig{File: "tepache-hello_1.0.0.orig.tar.gz", SHA256: h},
		Builds: map[string]repo.Build{"bookworm": b("1.0.0-0~tepache1+deb12"), "trixie": b("1.0.0-0~tepache1+deb13")}}}
	f.sync(t)
}
