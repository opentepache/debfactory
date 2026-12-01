//go:build integration

package ci

import (
	"strings"
	"testing"

	"debfactory/internal/ci/citest"
	"debfactory/internal/version"
)

// TestCIMainSelectiveRebuild (specs/010, T020): el paso 3b de ci main aplica
// la misma decisión que la PR con el rango <último main>..HEAD: sin cambios
// de construcción no compara lo publicado; con cambios, sí; lee la etiqueta
// rebuild-all de todas las PR integradas en el rango; y si la API falla,
// compara todo.
func TestCIMainSelectiveRebuild(t *testing.T) {
	f := newMainFixture(t)
	tool := newToolRepo(t)
	v1 := tool.commit(map[string]string{"build-paths.txt": testBuildPaths, "internal/build/a.go": "a", "docs/x.md": "x"})
	docs := tool.commit(map[string]string{"docs/x.md": "y"})
	code := tool.commit(map[string]string{"internal/build/a.go": "b"})
	docs2 := tool.commit(map[string]string{"docs/x.md": "z"})
	docs3 := tool.commit(map[string]string{"docs/x.md": "w"})
	docs4 := tool.commit(map[string]string{"docs/x.md": "v"})
	if err := f.main(); err != nil {
		t.Fatal(err)
	}
	f.mergeStatePR()
	f.toolDir = tool.dir
	// bump sube la herramienta en un commit propio (con su PR integrada, si
	// labels no es nil) y ejecuta main.
	bump := func(to string, labels []string) {
		t.Helper()
		c := f.g.Clone()
		c.Write(ToolFile, to+"\n")
		sha := c.Commit("herramienta " + to[:7])
		c.Push()
		if labels != nil {
			f.gh.AddMergedPR(labels, sha)
		}
		version.Commit = to
	}
	run := func(name string, compared int, line string) {
		t.Helper()
		if err := f.main(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, f.out.String())
		}
		if len(f.built) != compared || !strings.Contains(f.out.String(), line) {
			t.Errorf("%s: comparados %v, se esperaban %d y %q\n%s", name, f.built, compared, line, f.out.String())
		}
	}
	// La versión de la fixture no está en el repositorio de la herramienta:
	// no se puede comparar → todo.
	bump(v1, []string{})
	run("commit desconocido", 4, "no se pudo comparar")
	bump(docs, []string{})
	run("sin cambios de construcción", 0, "sin cambios de construcción → solo validar")
	bump(code, []string{})
	run("cambios de construcción", 4, "cambia internal/build/a.go → comparar todo")
	// Dos PR en el rango; solo la primera tiene rebuild-all.
	bump(docs2, []string{"rebuild-all"})
	bump(docs3, []string{"otra"})
	run("rebuild-all en una PR del rango", 4, "etiqueta rebuild-all → comparar todo")
	// La API de PR falla: se toma rebuild-all.
	f.gh.FailPrefix = "/repos/" + citest.Repo + "/commits/"
	bump(docs4, nil)
	run("API caída", 4, "se toma rebuild-all")
}
