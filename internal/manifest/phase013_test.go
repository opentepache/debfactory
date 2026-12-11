package manifest

import (
	"os"
	"strings"
	"testing"
)

func readGoFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../testdata/fixtures/level2-go/tepache-hello-go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestGoManifest: un manifiesto de nivel 2 en Go pasa el schema y las reglas
// (specs/013, data-model §Manifiesto).
func TestGoManifest(t *testing.T) {
	m, err := Parse([]byte(readGoFixture(t)), "packages/tepache-hello-go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(m, repoConfig(t), nil); err != nil {
		t.Fatal(err)
	}
	if m.Deps.Manager != "go" || m.Toolchain.Name != "go" || m.Toolchain.Signing.Kind() != "gpg" {
		t.Fatalf("decodificación: %+v", m)
	}
	u, err := m.Toolchain.RenderURL(m.Toolchain.URL, "arm64")
	if err != nil || u != "https://dl.google.com/go/go1.27.5.linux-arm64.tar.gz" {
		t.Errorf("toolchain url = %s, %v", u, err)
	}
}

// TestPhase013Rules: reglas de deps por gestor y excepciones con rutas de
// módulo (contracts/level2-go.md §1).
func TestPhase013Rules(t *testing.T) {
	g := readGoFixture(t)
	noTC := g[:strings.Index(g, "toolchain:\n")] + "deps:\n  manager: go\n"
	cases := map[string]struct{ src, rel, want string }{
		"deps sin toolchain": {noTC, "tepache-hello-go", "deps: requiere toolchain"},
		"go con toolchain zig": {strings.Replace(g, "  name: go\n", "  name: zig\n", 1),
			"tepache-hello-go", "deps.manager: con manager go, toolchain.name debe ser go (es zig)"},
		"go con skip": {g + "  skip: {example.com/x: only needed on windows}\n",
			"tepache-hello-go", "deps.skip: no aplica con manager go (el conjunto vendorizado ya es el mínimo)"},
		"go con exclude_paths": {g + "  exclude_paths: [examples/]\n",
			"tepache-hello-go", "deps.exclude_paths: no aplica con manager go"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m, err := Parse([]byte(c.src), "packages/"+c.rel+".yaml")
			if err != nil {
				t.Fatalf("no pasa el schema: %v", err)
			}
			err = Check(m, repoConfig(t), nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v\nse esperaba %q", err, c.want)
			}
		})
	}
	// Una excepción con ruta de módulo pasa el schema y las reglas.
	src := g + "license_exceptions:\n  - dependency: github.com/foo/bar.v2~x\n    licenses: [MPL-2.0]\n    reason: the license text is in a NOTICE file\n    file: NOTICE\n"
	m, err := Parse([]byte(src), "packages/tepache-hello-go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(m, repoConfig(t), nil); err != nil {
		t.Fatal(err)
	}
	// Schema: gestor desconocido.
	if _, err := Parse([]byte(strings.Replace(g, "manager: go", "manager: cargo", 1)), "packages/tepache-hello-go.yaml"); err == nil {
		t.Error("manager: cargo debería rechazarlo el schema")
	}
}
