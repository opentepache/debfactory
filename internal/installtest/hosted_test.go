package installtest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/config"
	"debfactory/internal/manifest"
	"debfactory/internal/testutil"
)

// TestTestDebRejects (T027): suite desconocida, suite o arquitectura
// excluidas y .deb inexistente fallan antes de arrancar contenedores.
func TestTestDebRejects(t *testing.T) {
	root := testutil.ProjectRoot()
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Validate(root, cfg, "buf")
	if err != nil {
		t.Fatal(err)
	}
	m.Exclude.Suites = map[string]string{"sid": "rompe en sid"}
	m.Exclude.Arches = map[string]string{"arm64": "no cabe en el runner"}
	for _, c := range []struct{ suite, arch, deb, want string }{
		{"nada", "amd64", "x.deb", "no está en la configuración"},
		{"sid", "amd64", "x.deb", "excluye la suite"},
		{"trixie", "arm64", "x.deb", "excluye la arquitectura"},
		{"trixie", "amd64", "/no/existe.deb", "inputs"},
	} {
		_, err := TestDeb(context.Background(), cfg, m, c.suite, c.arch, c.deb, t.TempDir())
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// TestTestDebLevel2Vars: un paquete de nivel 2 (sin arch_map) no falla al
// leer test.expect (el PR 18 de packages falló así con ghostty).
func TestTestDebLevel2Vars(t *testing.T) {
	root := filepath.Join(testutil.RepoRoot(), "testdata", "fixtures", "ghostty")
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Parse(mustRead(t, filepath.Join(root, "ghostty.yaml")), "packages/ghostty/ghostty.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = TestDeb(context.Background(), cfg, m, "trixie", "amd64", "/no/existe.deb", t.TempDir())
	if err == nil || strings.Contains(err.Error(), "arch_map") || !strings.Contains(err.Error(), "inputs") {
		t.Fatalf("se esperaba llegar a leer el .deb (inputs), no fallar en arch_map: %v", err)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
