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

// TestDecide (specs/012, T002): solo la etiqueta (o no poder leerla) compara
// todo; las rutas de construcción, la configuración, la política y la
// diferencia no calculable solo informan. Prefijos y rutas exactas,
// comentarios, un cambio de la propia lista y la lista de la versión nueva
// (aunque el binario tenga otra) siguen igual que en la fase 010.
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
		name        string
		from, to    string
		config      []string
		policy      []string
		label       bool
		labelDetail string
		reason      string
		all         bool
		paths       string
		detail      bool // Detail lleno (no se pudo comparar la herramienta)
		selfCommit  string
	}{
		{name: "solo docs", from: base, to: docs, reason: ReasonNone},
		{name: "código de construcción", from: docs, to: code, reason: ReasonNone, paths: "internal/build/a.go"},
		{name: "ruta exacta", from: code, to: sum, reason: ReasonNone, paths: "go.sum"},
		{name: "cambia la lista", from: sum, to: list, reason: ReasonNone, paths: "build-paths.txt"},
		{name: "lista de la versión nueva", from: list, to: docs2, reason: ReasonNone, paths: "docs/x.md"},
		{name: "config", from: base, to: docs, config: []string{"config/debfactory.yaml"}, reason: ReasonNone},
		{name: "política", config: []string{"config/licenses.yaml"}, policy: []string{"licenses"}, reason: ReasonNone},
		{name: "etiqueta", from: base, to: docs, label: true, reason: ReasonLabel, all: true},
		{name: "etiqueta + construcción", from: docs, to: code, label: true, reason: ReasonLabel, all: true, paths: "internal/build/a.go"},
		{name: "etiquetas ilegibles", from: docs, to: code, labelDetail: "PR_LABELS no es JSON", reason: ReasonLabelsUnreadable, all: true, paths: "internal/build/a.go"},
		{name: "ilegibles gana a etiqueta", label: true, labelDetail: "API caída", reason: ReasonLabelsUnreadable, all: true},
		{name: "commit viejo inexistente", from: strings.Repeat("0", 40), to: code, reason: ReasonNone, detail: true},
		{name: "sin build-paths.txt en to", from: docs2, to: noList, reason: ReasonNone, detail: true},
		{name: "no comparable + etiquetas ilegibles", from: strings.Repeat("0", 40), to: code, labelDetail: "x", reason: ReasonLabelsUnreadable, all: true, detail: true},
		{name: "sin lista en to pero to es el binario: embebida", from: docs2, to: noList, reason: ReasonNone,
			paths: "build-paths.txt", selfCommit: noList},
		{name: "sin cambio de herramienta", from: "", to: "", reason: ReasonNone},
	}
	old := version.Commit
	defer func() { version.Commit = old }()
	for _, c := range cases {
		version.Commit = c.selfCommit
		got := Decide(ctx, RebuildInput{ToolGit: r.dir, From: c.from, To: c.to, Config: c.config, Policy: c.policy, Label: c.label, LabelDetail: c.labelDetail})
		if got.Reason != c.reason || got.All != c.all || strings.Join(got.Paths, " ") != c.paths || (got.Detail != "") != c.detail ||
			got.LabelsUnreadable != (c.labelDetail != "") || got.LabelDetail != c.labelDetail || strings.Join(got.Policy, " ") != strings.Join(c.policy, " ") {
			t.Errorf("%s: %+v (se esperaba %s, all %v, paths %q, detail %v)", c.name, got, c.reason, c.all, c.paths, c.detail)
		}
	}
	if got := Decide(ctx, RebuildInput{From: base, To: docs}); got.Detail == "" || got.All {
		t.Errorf("sin repositorio: %+v", got)
	}
	if got := Decide(ctx, RebuildInput{ToolGit: r.dir, From: docs, To: code, ToolDetail: "no se pudo leer"}); got.Detail != "no se pudo leer" || len(got.Paths) != 0 || got.All {
		t.Errorf("ToolDetail: %+v", got)
	}
}

// TestRebuildLines (specs/012, T010): los formatos de contracts/pipeline.md:
// una línea reconstrucción: y los avisos en orden herramienta →
// configuración → política, sin la coletilla de acción cuando se compara
// todo.
func TestRebuildLines(t *testing.T) {
	a, b := "3cb07c7aaaa", "be2dacbbbbb"
	only := "reconstrucción: solo los paquetes cambiados; lo publicado no se compara"
	cases := []struct {
		r    RebuildDecision
		want []string
	}{
		{RebuildDecision{From: a, To: b, Reason: ReasonNone},
			[]string{only, "aviso: herramienta 3cb07c7..be2dacb, sin cambios de construcción"}},
		{RebuildDecision{From: a, To: b, Paths: []string{"internal/build/level2.go", "go.sum", "go.mod"}, Reason: ReasonNone},
			[]string{only, "aviso: herramienta 3cb07c7..be2dacb cambia internal/build/level2.go (+2) sin comprobar lo publicado; pon rebuild-all para comprobarlo"}},
		{RebuildDecision{From: a, To: b, Detail: "commit no encontrado", Reason: ReasonNone},
			[]string{only, "aviso: no se pudo comparar herramienta 3cb07c7..be2dacb (commit no encontrado); pon rebuild-all si el cambio puede alterar los paquetes"}},
		{RebuildDecision{Detail: "historia reescrita", Reason: ReasonNone},
			[]string{only, "aviso: no se pudo calcular qué cambió (historia reescrita); pon rebuild-all si el cambio puede alterar los paquetes"}},
		{RebuildDecision{Config: []string{"config/debfactory.yaml", "config/licenses.yaml"}, Policy: []string{"licenses", "lintian"}, Reason: ReasonNone},
			[]string{only,
				"aviso: cambia config/debfactory.yaml config/licenses.yaml sin comprobar lo publicado; se validaron todos los manifiestos",
				"aviso: cambia la política de contenido (licenses, lintian); se recomienda rebuild-all: solo una construcción revela si lo publicado la sigue cumpliendo"}},
		{RebuildDecision{Label: true, Reason: ReasonLabel, All: true},
			[]string{"reconstrucción: etiqueta rebuild-all → comparar todo"}},
		{RebuildDecision{From: a, To: b, Paths: []string{"go.sum"}, Config: []string{"config/debfactory.yaml"}, Policy: []string{"lintian"}, Label: true, Reason: ReasonLabel, All: true},
			[]string{"reconstrucción: etiqueta rebuild-all → comparar todo",
				"aviso: herramienta 3cb07c7..be2dacb cambia go.sum",
				"aviso: cambia config/debfactory.yaml",
				"aviso: cambia la política de contenido (lintian)"}},
		{RebuildDecision{LabelsUnreadable: true, LabelDetail: "API caída", Reason: ReasonLabelsUnreadable, All: true},
			[]string{"reconstrucción: no se pudieron leer las etiquetas (API caída) → comparar todo (falla segura)"}},
		{RebuildDecision{Reason: ReasonNone}, nil},
	}
	for _, c := range cases {
		if got := c.r.Lines(); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%+v:\n%s\nse esperaba:\n%s", c.r, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}
