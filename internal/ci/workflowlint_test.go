package ci

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/testutil"

	"go.yaml.in/yaml/v3"
)

// TestWorkflowTemplates (T032): las plantillas de ci/workflows pasan ci-lint.
func TestWorkflowTemplates(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(testutil.RepoRoot(), "ci", "workflows", "*.yml"))
	if len(files) < 2 {
		t.Fatalf("faltan plantillas: %v", files)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if probs := LintWorkflow(filepath.Base(f), b); len(probs) > 0 {
			t.Errorf("%s:\n%s", f, strings.Join(probs, "\n"))
		}
	}
}

// TestToolWorkflow: el workflow que publica el binario de debfactory fija sus
// acciones por sha, compila sin escritura del repositorio y el job que publica
// no ejecuta código del repositorio (no hace checkout).
func TestToolWorkflow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(), ".github", "workflows", "tool.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf workflow
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	for name, job := range wf.Jobs {
		for _, st := range job.Steps {
			if u, _ := st["uses"].(string); u != "" && !pinnedAction.MatchString(u) {
				t.Errorf("job %s: acción sin fijar por sha: %s", name, u)
			}
		}
	}
	build, release := wf.Jobs["build"], wf.Jobs["release"]
	if p, _ := build.Permissions.(map[string]any); p["contents"] != "read" {
		t.Errorf("build: contents MUST ser read: %v", build.Permissions)
	}
	for _, st := range release.Steps {
		if u, _ := st["uses"].(string); strings.HasPrefix(u, "actions/checkout@") {
			t.Error("release no puede hacer checkout del repositorio")
		}
	}
	for _, want := range []string{"CGO_ENABLED=0", "-trimpath", "go-version-file: go.mod", "attest-build-provenance"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("tool.yml sin %q (receta reproducible y atestada)", want)
		}
	}
}

// TestWorkflowLintRejects (T032): cada workflow de testdata/workflows/bad-*
// tiene un problema; la primera línea del archivo dice cuál ("# espera: …").
func TestWorkflowLintRejects(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(testutil.RepoRoot(), "testdata", "workflows", "bad-*.yml"))
	if len(files) == 0 {
		t.Fatal("sin casos")
	}
	for _, f := range files {
		b, _ := os.ReadFile(f)
		first, _, _ := strings.Cut(string(b), "\n")
		want := strings.TrimSpace(strings.TrimPrefix(first, "# espera:"))
		probs := strings.Join(LintWorkflow(filepath.Base(f), b), "\n")
		if !strings.Contains(probs, want) {
			t.Errorf("%s: se esperaba %q en:\n%s", filepath.Base(f), want, probs)
		}
	}
}
