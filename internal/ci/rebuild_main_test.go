//go:build integration

package ci

import (
	"strings"
	"testing"

	"debfactory/internal/ci/citest"
	"debfactory/internal/version"
)

// TestCIMainSelectiveRebuild (specs/012, T014): el paso 3b de ci main
// aplica la misma decisión que la PR con el rango <último main>..HEAD: un
// cambio de herramienta, con o sin cambios de construcción, o de config/ no
// compara lo publicado y lo dice en avisos; lee la etiqueta rebuild-all de
// todas las PR integradas en el rango; y si la API falla, compara todo.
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
	// push sube la herramienta (o cambia config/) en un commit propio, con
	// su PR integrada si labels no es nil.
	push := func(files map[string]string, labels []string) {
		t.Helper()
		c := f.g.Clone()
		for p, v := range files {
			c.Write(p, v)
		}
		sha := c.Commit("cambio")
		c.Push()
		if labels != nil {
			f.gh.AddMergedPR(labels, sha)
		}
	}
	bump := func(to string, labels []string) {
		t.Helper()
		push(map[string]string{ToolFile: to + "\n"}, labels)
		version.Commit = to
	}
	run := func(name string, compared int, lines ...string) {
		t.Helper()
		if err := f.main(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, f.out.String())
		}
		for _, l := range lines {
			if !strings.Contains(f.out.String(), l) {
				t.Errorf("%s: falta %q\n%s", name, l, f.out.String())
			}
		}
		if len(f.built) != compared {
			t.Errorf("%s: comparados %v, se esperaban %d\n%s", name, f.built, compared, f.out.String())
		}
	}
	only := "reconstrucción: solo los paquetes cambiados; lo publicado no se compara"
	// La versión de la fixture no está en el repositorio de la herramienta:
	// solo un aviso.
	bump(v1, []string{})
	run("commit desconocido", 0, only, "aviso: no se pudo comparar herramienta")
	bump(docs, []string{})
	run("sin cambios de construcción", 0, only, "sin cambios de construcción")
	bump(code, []string{})
	run("cambios de construcción", 0, only, "cambia internal/build/a.go sin comprobar lo publicado")
	// config/: valida y avisa, sin comparar; con política, recomienda.
	cfgFile := f.g.Clone().ReadFile("config/debfactory.yaml")
	push(map[string]string{"config/debfactory.yaml": strings.Replace(cfgFile, "keep: 3 ", "keep: 3  ", 1)}, []string{})
	run("config", 0, only, "aviso: cambia config/debfactory.yaml sin comprobar lo publicado")
	push(map[string]string{"config/debfactory.yaml": strings.Replace(cfgFile, `    - "^copyright-"`, "    - \"^copyright-\"\n    - \"^nueva-\"", 1)}, []string{})
	run("política", 0, "aviso: cambia la política de contenido (lintian); se recomienda rebuild-all")
	// Dos PR en el rango; solo la primera tiene rebuild-all.
	bump(docs2, []string{"rebuild-all"})
	bump(docs3, []string{"otra"})
	run("rebuild-all en una PR del rango", 4, "reconstrucción: etiqueta rebuild-all → comparar todo")
	// La API de PR falla: se compara todo (falla segura).
	f.gh.FailPrefix = "/repos/" + citest.Repo + "/commits/"
	bump(docs4, nil)
	run("API caída", 4, "reconstrucción: no se pudieron leer las etiquetas (no se pudieron leer las PR de")
}
