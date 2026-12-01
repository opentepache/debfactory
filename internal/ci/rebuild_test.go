package ci

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/version"
)

// toolRepo es un repositorio git temporal que hace de herramienta.
type toolRepo struct {
	t   *testing.T
	dir string
}

func newToolRepo(t *testing.T) *toolRepo {
	t.Helper()
	r := &toolRepo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	return r
}

func (r *toolRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit escribe los archivos (contenido vacío = borrar) y devuelve el sha.
func (r *toolRepo) commit(files map[string]string) string {
	r.t.Helper()
	for p, c := range files {
		full := filepath.Join(r.dir, p)
		if c == "" {
			os.Remove(full)
			continue
		}
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte(c), 0o644)
	}
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", "x")
	return r.git("rev-parse", "HEAD")
}

const testBuildPaths = "# conjunto de prueba\ninternal/build/\ngo.sum   # exacta\nbuild-paths.txt\n"

// TestDecide (specs/010, T018): motivos none, build-paths, config, label y
// diff-unavailable; prefijos y rutas exactas; comentarios; un cambio de la
// propia lista; la lista de la versión nueva (aunque el binario tenga otra);
// y la precedencia de los motivos.
func TestDecide(t *testing.T) {
	ctx := context.Background()
	r := newToolRepo(t)
	base := r.commit(map[string]string{"build-paths.txt": testBuildPaths, "internal/build/a.go": "a", "docs/x.md": "x", "go.sum": "1"})
	docs := r.commit(map[string]string{"docs/x.md": "y", "go.summary": "no es go.sum"})
	code := r.commit(map[string]string{"internal/build/a.go": "b"})
	sum := r.commit(map[string]string{"go.sum": "2"})
	list := r.commit(map[string]string{"build-paths.txt": testBuildPaths + "docs/\n"})
	docs2 := r.commit(map[string]string{"docs/x.md": "z"})
	noList := r.commit(map[string]string{"build-paths.txt": ""})

	cases := []struct {
		name       string
		from, to   string
		config     []string
		label      bool
		reason     string
		all        bool
		paths      string
		selfCommit string
	}{
		{name: "solo docs", from: base, to: docs, reason: ReasonNone},
		{name: "código de construcción", from: docs, to: code, reason: ReasonBuildPaths, all: true, paths: "internal/build/a.go"},
		{name: "ruta exacta", from: code, to: sum, reason: ReasonBuildPaths, all: true, paths: "go.sum"},
		{name: "cambia la lista", from: sum, to: list, reason: ReasonBuildPaths, all: true, paths: "build-paths.txt"},
		{name: "lista de la versión nueva", from: list, to: docs2, reason: ReasonBuildPaths, all: true, paths: "docs/x.md"},
		{name: "config", from: base, to: docs, config: []string{"config/debfactory.yaml"}, reason: ReasonConfig, all: true},
		{name: "etiqueta", from: base, to: docs, label: true, reason: ReasonLabel, all: true},
		{name: "precedencia build-paths > label", from: docs, to: code, label: true, reason: ReasonBuildPaths, all: true, paths: "internal/build/a.go"},
		{name: "commit viejo inexistente", from: strings.Repeat("0", 40), to: code, reason: ReasonDiffUnavailable, all: true},
		{name: "sin build-paths.txt en to", from: docs2, to: noList, reason: ReasonDiffUnavailable, all: true},
		{name: "sin lista en to pero to es el binario: embebida", from: docs2, to: noList, reason: ReasonBuildPaths, all: true,
			paths: "build-paths.txt", selfCommit: noList},
		{name: "sin cambio de herramienta", from: "", to: "", reason: ReasonNone},
	}
	old := version.Commit
	defer func() { version.Commit = old }()
	for _, c := range cases {
		version.Commit = c.selfCommit
		got := Decide(ctx, r.dir, c.from, c.to, c.config, c.label)
		if got.Reason != c.reason || got.All != c.all || strings.Join(got.Paths, " ") != c.paths {
			t.Errorf("%s: %+v (se esperaba %s, all %v, paths %q)", c.name, got, c.reason, c.all, c.paths)
		}
	}
	if got := Decide(ctx, "", base, docs, nil, false); got.Reason != ReasonDiffUnavailable || !got.All {
		t.Errorf("sin repositorio: %+v", got)
	}
}

// TestRebuildLines (specs/010, T026): los formatos de contracts/pipeline.md,
// una línea por causa en orden de precedencia.
func TestRebuildLines(t *testing.T) {
	a, b := "3cb07c7aaaa", "be2dacbbbbb"
	cases := []struct {
		r    RebuildDecision
		want []string
	}{
		{RebuildDecision{From: a, To: b, Reason: ReasonNone},
			[]string{"reconstrucción: herramienta 3cb07c7..be2dacb, sin cambios de construcción → solo validar"}},
		{RebuildDecision{From: a, To: b, Paths: []string{"internal/build/level2.go", "go.sum", "go.mod"}, Reason: ReasonBuildPaths, All: true},
			[]string{"reconstrucción: herramienta 3cb07c7..be2dacb, cambia internal/build/level2.go (+2) → comparar todo"}},
		{RebuildDecision{Label: true, Reason: ReasonLabel, All: true},
			[]string{"reconstrucción: etiqueta rebuild-all → comparar todo"}},
		{RebuildDecision{From: a, To: b, Reason: ReasonDiffUnavailable, Detail: "commit no encontrado", Label: true, All: true},
			[]string{"reconstrucción: no se pudo comparar 3cb07c7..be2dacb (commit no encontrado) → comparar todo",
				"reconstrucción: etiqueta rebuild-all → comparar todo"}},
		{RebuildDecision{Reason: ReasonNone}, nil},
	}
	for _, c := range cases {
		if got := c.r.Lines(); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%+v:\n%s\nse esperaba:\n%s", c.r, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}
