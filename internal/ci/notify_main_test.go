//go:build integration

package ci

import (
	"context"
	"errors"
	"strings"
	"testing"

	"debfactory/internal/ci/citest"
)

// TestCIMainClosesGlobalStages (specs/010, T032): un fallo en generate abre
// su issue y deja la marca de fallo informado; la ejecución siguiente que
// pasa lo cierra con un comentario que enlaza la ejecución, igual que los
// issues abiertos de sign, validate y el de respaldo (pipeline).
func TestCIMainClosesGlobalStages(t *testing.T) {
	f := newMainFixture(t)
	tmp := t.TempDir()
	runMain := func(failGenerate bool) error {
		f.all.Write(f.out.Bytes())
		f.out.Reset()
		r := f.runner(f.checkout())
		r.Env.RunnerTemp = tmp
		if failGenerate {
			r.Repo.AfterGenerate = func(string) error { return errors.New("aptly roto") }
		}
		return r.Dispatch(context.Background(), "main", Options{Jobs: 4})
	}
	if err := runMain(true); err == nil {
		t.Fatalf("se esperaba el fallo de generate\n%s", f.out.String())
	}
	if !openIssueFor(f, "en generate") {
		t.Fatalf("no se abrió el issue de generate: %+v", f.gh.OpenIssues())
	}
	if ok, _ := alreadyReported(tmp, "generate"); !ok {
		t.Error("falta la marca de fallo informado")
	}
	for _, stage := range []string{"sign", "validate", "pipeline"} {
		n := len(f.gh.Issues) + 100
		f.gh.Issues[n] = &citest.Issue{Number: n, Title: "fallo: pipeline - en " + stage, State: "open", Labels: []string{"pipeline-failure"},
			Body: "<!-- debfactory:failure package=pipeline version=- stage=" + stage + " -->\nx"}
	}
	if err := runMain(false); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if is := f.gh.OpenIssues(); len(is) != 0 {
		t.Errorf("quedaron issues abiertos: %+v", is)
	}
	for _, is := range f.gh.Issues {
		if len(is.Comments) == 0 || !strings.Contains(is.Comments[len(is.Comments)-1], "/actions/runs/1000") {
			t.Errorf("el issue %q se cerró sin enlazar la ejecución: %q", is.Title, is.Comments)
		}
	}
}
