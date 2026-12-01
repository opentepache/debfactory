package ci

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"debfactory"
	"debfactory/internal/repo"
)

// TestPlanPRRebuild (specs/010, T019): un cambio de debfactory.version sin
// cambios de construcción no compara lo publicado (salvo los paquetes con
// manifiesto o lockfile cambiado); con cambios de construcción, con config/
// cambiado o con la etiqueta rebuild-all, compara todo; la decisión queda en
// el JSON del plan; y con paths no vacío nada deja all en falso (FR-009).
func TestPlanPRRebuild(t *testing.T) {
	cfg := testConfig(t)
	ctx := context.Background()
	tool := newToolRepo(t)
	v1 := tool.commit(map[string]string{"build-paths.txt": testBuildPaths, "internal/build/a.go": "a", "docs/x.md": "x"})
	docs := tool.commit(map[string]string{"docs/x.md": "y"})
	code := tool.commit(map[string]string{"internal/build/a.go": "b"})

	root := fixtureRoot(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	os.WriteFile(filepath.Join(root, ToolFile), []byte(v1+"\n"), 0o644)
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-qm", "base")
	st, _ := repo.ReadState(root)
	published := 0
	for _, ps := range st.Packages {
		published += len(ps)
	}
	if published == 0 {
		t.Fatal("el fixture no tiene versiones publicadas")
	}
	plan := func(in PRInput) *Plan {
		t.Helper()
		p, err := PlanPR(ctx, root, cfg, "main", st, in)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	bump := func(branch, to string) {
		t.Helper()
		git("checkout", "-q", "main")
		git("checkout", "-qb", branch)
		os.WriteFile(filepath.Join(root, ToolFile), []byte(to+"\n"), 0o644)
		git("commit", "-qam", "tool")
	}
	in := PRInput{ToolGit: tool.dir}

	// Sin cambios de construcción: solo validar.
	bump("docs", docs)
	p := plan(in)
	if len(p.Compare) != 0 || p.Rebuild == nil || p.Rebuild.Reason != ReasonNone || p.Rebuild.All {
		t.Errorf("sin cambios de construcción: %s %+v", p.Summary(), p.Rebuild)
	}
	b, _ := json.Marshal(p)
	if !strings.Contains(string(b), `"rebuild":{"from":"`+v1) {
		t.Errorf("Plan.Rebuild no está en el JSON: %s", b)
	}
	// Con la etiqueta: todo. Otra etiqueta no cambia nada; PR_LABELS ilegible
	// cuenta como la etiqueta.
	if p := plan(PRInput{ToolGit: tool.dir, Labels: []string{"rebuild-all"}}); len(p.Compare) != published || p.Rebuild.Reason != ReasonLabel {
		t.Errorf("rebuild-all: %s %+v", p.Summary(), p.Rebuild)
	}
	if p := plan(PRInput{ToolGit: tool.dir, Labels: []string{"otra"}}); len(p.Compare) != 0 {
		t.Errorf("otra etiqueta: %s", p.Summary())
	}
	if p := plan(PRInput{ToolGit: tool.dir, LabelsUnreadable: true}); len(p.Compare) != published {
		t.Errorf("etiquetas ilegibles: %s", p.Summary())
	}
	// Un paquete con manifiesto cambiado se compara aunque no haya cambios
	// de construcción.
	editFile(t, filepath.Join(root, "packages/bob/bob.lock.yaml"), "", "# cambio\n")
	git("commit", "-qam", "bob")
	if p := plan(in); len(p.Compare) != 1 || p.Compare[0].Package != "bob" {
		t.Errorf("herramienta + lockfile de bob: %s", p.Summary())
	}

	// Con cambios de construcción: todo, con la ruta en el informe.
	bump("code", code)
	p = plan(in)
	if len(p.Compare) != published || p.Rebuild.Reason != ReasonBuildPaths || strings.Join(p.Rebuild.Paths, " ") != "internal/build/a.go" {
		t.Errorf("cambios de construcción: %s %+v", p.Summary(), p.Rebuild)
	}
	// FR-009: con paths no vacío, ninguna combinación de entradas deja all
	// en falso.
	for _, alt := range []PRInput{{ToolGit: tool.dir}, {ToolGit: tool.dir, Labels: []string{}}, {ToolGit: tool.dir, Labels: []string{"no-rebuild"}},
		{ToolGit: tool.dir, LabelsUnreadable: false}} {
		os.Setenv("PR_LABELS", "[]")
		if p := plan(alt); !p.Rebuild.All || len(p.Compare) != published {
			t.Errorf("%+v: se omitió la reconstrucción con cambios de construcción", alt)
		}
		os.Unsetenv("PR_LABELS")
	}

	// config/ cambiado: todo, aunque la herramienta no cambie.
	git("checkout", "-q", "main")
	git("checkout", "-qb", "config")
	editFile(t, filepath.Join(root, "config/debfactory.yaml"), "keep: 3 ", "keep: 3  ")
	git("commit", "-qam", "config")
	if p := plan(in); len(p.Compare) != published || p.Rebuild.Reason != ReasonConfig {
		t.Errorf("config: %s %+v", p.Summary(), p.Rebuild)
	}
}

// TestBuildPathsFile (specs/010, T021): build-paths.txt de la herramienta se
// contiene a sí mismo y cubre el código de construcción, no la documentación.
func TestBuildPathsFile(t *testing.T) {
	s := ParseBuildPaths(debfactory.BuildPaths)
	for _, p := range []string{"build-paths.txt", "internal/build/level2.go", "go.sum", "internal/installtest/run.go", "schema/manifest.v1.schema.json"} {
		if !s.Match(p) {
			t.Errorf("%s debería estar en el conjunto de construcción", p)
		}
	}
	for _, p := range []string{"docs/operacion-ci.md", "internal/site/render.go", "internal/ci/plan.go", "README.md"} {
		if s.Match(p) {
			t.Errorf("%s no debería estar en el conjunto de construcción", p)
		}
	}
}
