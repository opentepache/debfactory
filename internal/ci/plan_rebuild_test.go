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

// TestPlanPRRebuild (specs/012, T006, T015, T016): un cambio de
// debfactory.version o de config/ no compara lo publicado, toque o no rutas de
// construcción o política de contenido (solo avisa); los paquetes con
// manifiesto o lockfile cambiado se prueban o comparan como siempre; solo la
// etiqueta rebuild-all o no poder leerla compara todo; y la decisión queda en
// el JSON del plan.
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
	branch := func(name string) {
		t.Helper()
		git("checkout", "-q", "main")
		git("checkout", "-qb", name)
	}
	bump := func(name, to string) {
		t.Helper()
		branch(name)
		os.WriteFile(filepath.Join(root, ToolFile), []byte(to+"\n"), 0o644)
		git("commit", "-qam", "tool")
	}
	in := PRInput{ToolGit: tool.dir}
	none := func(name string, p *Plan) {
		t.Helper()
		if len(p.Compare) != 0 || p.Rebuild == nil || p.Rebuild.All || p.Rebuild.Reason != ReasonNone {
			t.Errorf("%s: se compara lo publicado: %s %+v", name, p.Summary(), p.Rebuild)
		}
	}

	// Sin cambios de construcción: nada.
	bump("docs", docs)
	p := plan(in)
	none("sin cambios de construcción", p)
	b, _ := json.Marshal(p)
	if !strings.Contains(string(b), `"rebuild":{"from":"`+v1) {
		t.Errorf("Plan.Rebuild no está en el JSON: %s", b)
	}
	// Con la etiqueta: todo. Otra etiqueta no cambia nada; PR_LABELS ilegible
	// cuenta como la etiqueta, con su propio motivo.
	if p := plan(PRInput{ToolGit: tool.dir, Labels: []string{"rebuild-all"}}); len(p.Compare) != published || p.Rebuild.Reason != ReasonLabel {
		t.Errorf("rebuild-all: %s %+v", p.Summary(), p.Rebuild)
	}
	if p := plan(PRInput{ToolGit: tool.dir, Labels: []string{"otra"}}); len(p.Compare) != 0 {
		t.Errorf("otra etiqueta: %s", p.Summary())
	}
	if p := plan(PRInput{ToolGit: tool.dir, LabelsUnreadable: true, LabelsError: "PR_LABELS: x"}); len(p.Compare) != published ||
		p.Rebuild.Reason != ReasonLabelsUnreadable || p.Rebuild.LabelDetail != "PR_LABELS: x" || p.Rebuild.Detail != "" {
		t.Errorf("etiquetas ilegibles: %s %+v", p.Summary(), p.Rebuild)
	}
	// Un paquete con lockfile cambiado se compara (misma versión publicada),
	// y solo ese.
	editFile(t, filepath.Join(root, "packages/bob/bob.lock.yaml"), "", "# cambio\n")
	git("commit", "-qam", "bob")
	if p := plan(in); len(p.Compare) != 1 || p.Compare[0].Package != "bob" {
		t.Errorf("herramienta + lockfile de bob: %s", p.Summary())
	}

	// Con cambios de construcción: nada, con la ruta en el aviso.
	bump("code", code)
	p = plan(in)
	none("cambios de construcción", p)
	if strings.Join(p.Rebuild.Paths, " ") != "internal/build/a.go" || !strings.Contains(strings.Join(p.Rebuild.Lines(), "\n"), "cambia internal/build/a.go sin comprobar lo publicado") {
		t.Errorf("cambios de construcción: falta el aviso: %v", p.Rebuild.Lines())
	}
	// La versión vieja no está en el repositorio de la herramienta: aviso.
	p = plan(PRInput{ToolGit: newToolRepo(t).dir})
	none("diferencia no calculable", p)
	if p.Rebuild.Detail == "" {
		t.Errorf("diferencia no calculable sin Detail: %+v", p.Rebuild)
	}

	// config/ cambiado (sin política): nada.
	branch("config")
	editFile(t, filepath.Join(root, "config/debfactory.yaml"), "keep: 3 ", "keep: 3  ")
	git("commit", "-qam", "config")
	p = plan(in)
	none("config", p)
	if strings.Join(p.Rebuild.Config, " ") != "config/debfactory.yaml" || len(p.Rebuild.Policy) != 0 {
		t.Errorf("config: %+v", p.Rebuild)
	}
	// Política de contenido (lintian): nada, con la recomendación.
	branch("policy")
	editFile(t, filepath.Join(root, "config/debfactory.yaml"), `    - "^copyright-"`, "    - \"^copyright-\"\n    - \"^nueva-\"")
	git("commit", "-qam", "lintian")
	p = plan(in)
	none("política", p)
	if strings.Join(p.Rebuild.Policy, " ") != "lintian" || !strings.Contains(strings.Join(p.Rebuild.Lines(), "\n"), "se recomienda rebuild-all") {
		t.Errorf("política: %+v %v", p.Rebuild, p.Rebuild.Lines())
	}
	if p := plan(PRInput{ToolGit: tool.dir, Labels: []string{"rebuild-all"}}); len(p.Compare) != published {
		t.Errorf("política + rebuild-all: %s", p.Summary())
	}

	// Un paquete cambiado + config: solo ese paquete (FR-001).
	branch("pkg-config")
	editFile(t, filepath.Join(root, "config/debfactory.yaml"), "keep: 3 ", "keep: 3  ")
	editFile(t, filepath.Join(root, "packages/bob/bob.lock.yaml"), "", "# cambio\n")
	git("commit", "-qam", "bob + config")
	p = plan(in)
	if len(p.Compare) != 1 || p.Compare[0].Package != "bob" || len(p.Test) != 0 || p.Rebuild.All {
		t.Errorf("paquete + config: %s %+v", p.Summary(), p.Rebuild)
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
