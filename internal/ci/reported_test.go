package ci

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/ci/citest"
	"debfactory/internal/repo"
	"debfactory/internal/report"
	"debfactory/internal/testutil"
)

// TestNotifyReported (specs/010, T031): el paso de respaldo (ci notify
// --stage-file) no abre otro issue si ci main terminó su informe o si murió
// en una etapa ya informada; si murió en otra etapa después de informar,
// abre o actualiza el issue de respaldo con esa etapa; sin marca, como antes.
func TestNotifyReported(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name, marker, stage string
		issue               bool
	}{
		{"terminó su informe", "test\ndone\n", "sync", false},
		{"murió en la etapa informada", "generate\n", "generate", false},
		{"murió en otra etapa", "test\n", "sync", true},
		{"sin marca", "", "sync", true},
	}
	for _, c := range cases {
		gh := citest.NewFakeGitHub(t)
		cfg := testConfig(t)
		cfg.CI.Repository = citest.Repo
		tmp := t.TempDir()
		vars := writerVars()
		vars["GITHUB_API_URL"], vars["RUNNER_TEMP"], vars["GITHUB_REPOSITORY"] = gh.URL, tmp, citest.Repo
		var out bytes.Buffer
		r := &Runner{Cfg: cfg, Env: newEnv(cfg, vars), Out: &report.Printer{Out: &out, Err: &out}, Repo: &repo.Env{DataDir: t.TempDir(), Cfg: cfg}}
		stageFile := filepath.Join(tmp, "debfactory-stage")
		os.WriteFile(stageFile, []byte(c.stage+"\n"), 0o644)
		if c.marker != "" {
			os.WriteFile(filepath.Join(tmp, ReportedFile), []byte(c.marker), 0o644)
		}
		if err := r.NotifyCmd(ctx, Options{Package: "pipeline", Version: "-", StageFile: stageFile, Reason: "la ejecución terminó antes de su informe"}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		is := gh.OpenIssues()
		if c.issue != (len(is) == 1) {
			t.Errorf("%s: issues = %+v\n%s", c.name, is, out.String())
			continue
		}
		if c.issue && is[0].Title != "fallo: pipeline - en "+c.stage {
			t.Errorf("%s: título %q", c.name, is[0].Title)
		}
		if !c.issue && !strings.Contains(out.String(), "no se abre otro issue") {
			t.Errorf("%s: el log no lo dice:\n%s", c.name, out.String())
		}
	}
}

// TestMarkReported (specs/010, T034): cada fallo informado agrega su etapa a
// la marca.
func TestMarkReported(t *testing.T) {
	tmp := t.TempDir()
	cfg := testConfig(t)
	vars := writerVars()
	vars["RUNNER_TEMP"] = tmp
	var out bytes.Buffer
	x := &run{Runner: &Runner{Cfg: cfg, Env: newEnv(cfg, vars), Out: &report.Printer{Out: &out, Err: &out}},
		notify: logNotifier{out: &report.Printer{Out: &out, Err: &out}}}
	x.fail(context.Background(), &report.Error{Stage: report.Generate, Cause: "x"})
	x.reported()
	b, _ := os.ReadFile(filepath.Join(tmp, ReportedFile))
	if string(b) != "generate\ndone\n" {
		t.Errorf("marca = %q", b)
	}
}

// TestGlobalStagesClosed (specs/010, T033): toda etapa que ci usa con
// failErr(…, "", "") (un fallo global) se cierra al pasar: está en
// globalStages o se cierra con su propia comprobación.
func TestGlobalStagesClosed(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(testutil.RepoRoot(), "internal", "ci", "*.go"))
	re := regexp.MustCompile(`failErr\(ctx, [^,]+, report\.(\w+), "", ""\)`)
	stageOf := map[string]report.Stage{}
	for _, s := range append(slices.Clone(globalStages), selfClosingStages...) {
		stageOf[string(s)] = s
	}
	found := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f)
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			found++
			name := m[1]
			ok := false
			for _, s := range append(slices.Clone(globalStages), selfClosingStages...) {
				if strings.EqualFold(strings.ReplaceAll(string(s), "-", ""), name) {
					ok = true
				}
			}
			if !ok {
				t.Errorf("%s: failErr con report.%s y paquete vacío, pero esa etapa no se cierra al pasar", filepath.Base(f), name)
			}
		}
	}
	if found == 0 {
		t.Fatal("no se encontró ninguna llamada failErr global")
	}
}
