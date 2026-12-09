//go:build e2e

package repotest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"debfactory/internal/config"
	"debfactory/internal/repo"
	"debfactory/internal/site"
)

// serveSite publica todo y sirve en http://repo la generación vigente con
// los archivos del sitio que leen los clientes (writeSiteData), como el
// hosting (FR-023). Las páginas las genera opentepache-site y se prueban en
// su repositorio (specs/011-site-app). Devuelve el modelo del sitio, el
// directorio servido y el estado.
func serveSite(t *testing.T, ctx context.Context) (*repo.Env, *site.Model, string, *repo.State) {
	t.Helper()
	e := e2eEnv(t)
	st := publishAll(t, ctx, e)
	m, err := site.FromData(e.Cfg, e.Root, st, e.DataDir, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	www := filepath.Join(t.TempDir(), "www")
	gen, err := filepath.EvalSymlinks(filepath.Join(repo.PublicDir(e.DataDir), "current"))
	if err != nil {
		t.Fatal(err)
	}
	copyDir(t, gen, www)
	writeSiteData(t, m, www)
	srv, err := StartServer(ctx, e.Cfg, www, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Stop)
	return e, m, www, st
}

// writeSiteData escribe en www lo que debfactory verify lee del sitio
// publicado (contracts/site-data.md de specs/011-site-app): site.json en la
// raíz y packages/<p>/<versión>/provenance.json, byte a byte.
func writeSiteData(t *testing.T, m *site.Model, www string) {
	t.Helper()
	js, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{site.ModelFile: append(js, '\n')}
	for _, p := range m.Packages {
		for _, v := range p.Versions {
			if len(v.ProvenanceFile) > 0 {
				files[filepath.Join("packages", p.Name, v.Version, "provenance.json")] = v.ProvenanceFile
			}
		}
	}
	for name, data := range files {
		p := filepath.Join(www, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestE2ESite ejecuta tal cual los bloques de la portada, los del modelo que
// opentepache-site escribe en el HTML, en todas las suites configuradas en amd64, e instala todos los paquetes
// publicados en cada suite (SC-002).
func TestE2ESite(t *testing.T) {
	ctx := context.Background()
	e, m, _, st := serveSite(t, ctx)
	blocks := ModelBlocks(m)
	steps := []string{"add", "verify-key", "remove"}
	for _, s := range e.Cfg.Suites {
		steps = append(steps, "add-"+s.Name)
	}
	for _, step := range steps {
		if blocks[step] == "" {
			t.Fatalf("falta el bloque %s en la portada", step)
		}
	}
	fpr := strings.ToUpper(e.Cfg.Repo.Signing.Masters[0])
	type combo struct {
		suite config.Suite
		arch  string
	}
	// Solo amd64 (specs/010, FR-017): los bloques del sitio no dependen de la
	// arquitectura, que ya prueba TestE2ERepo.
	var combos []combo
	for _, s := range e.Cfg.Suites {
		combos = append(combos, combo{s, "amd64"})
	}
	sem := make(chan struct{}, 4)
	var mu sync.Mutex
	t.Run("matriz", func(t *testing.T) {
		for _, cb := range combos {
			t.Run(cb.suite.Name+"-"+cb.arch, func(t *testing.T) {
				t.Parallel()
				sem <- struct{}{}
				defer func() { <-sem }()
				c, err := StartClient(ctx, cb.suite, cb.arch)
				if err != nil {
					t.Fatal(err)
				}
				defer c.Close()
				render := func(step string) string { return Render(blocks[step], e.Cfg.Repo.URL, TestURL, nil) }
				// La suite esperada: la que declara el sistema si está
				// configurada (en sid, el codename de testing: forky), o la
				// propia suite del contenedor (specs/007, FR-009, FR-010).
				want := cb.suite.Name
				codename, _ := c.Script(ctx, `. /etc/os-release; printf %s "${UBUNTU_CODENAME:-${DEBIAN_CODENAME:-$VERSION_CODENAME}}"`)
				if s, ok := e.Cfg.Suite(strings.TrimSpace(codename)); ok && !s.Catchall {
					want = s.Name
				}
				// El bloque de la versión del contenedor (escribe su suite tal
				// cual) y después el universal (el que se muestra primero, que
				// en sid elige testing).
				for _, step := range []string{"add-" + cb.suite.Name, "add"} {
					want := want
					if step != "add" {
						want = cb.suite.Name
					}
					out, err := c.Script(ctx, render(step))
					if err != nil {
						t.Fatalf("%s: %v", step, err)
					}
					if bad := AptWarnings(out, TestURL); len(bad) > 0 {
						t.Fatalf("%s: apt avisa del repositorio:\n%s", step, strings.Join(bad, "\n"))
					}
					if src, _ := c.Script(ctx, "cat /etc/apt/sources.list.d/debfactory.sources"); !strings.Contains(src, "Suites: "+want+"\n") {
						t.Errorf("%s: la suite elegida no es %s:\n%s", step, want, src)
					}
				}
				out, err := c.Script(ctx, render("verify-key"))
				if err != nil || !strings.Contains(strings.ReplaceAll(out, " ", ""), fpr) {
					t.Errorf("verify-key no muestra el fingerprint %s: %v\n%s", fpr, err, out)
				}
				pkgs := packagesIn(st, want)
				var names []string
				for n := range pkgs {
					names = append(names, n)
				}
				sort.Strings(names)
				if _, err := c.Script(ctx, "apt-get install -y "+strings.Join(names, " ")); err != nil {
					t.Fatalf("install: %v", err)
				}
				got, err := c.Installed(ctx, names...)
				if err != nil {
					t.Fatal(err)
				}
				for n, v := range pkgs {
					if got[n] != v {
						t.Errorf("%s: instalada %q, se esperaba %q", n, got[n], v)
					}
				}
				// Prioridad como backports (NotAutomatic y ButAutomaticUpgrades)
				// y la orden de la página de cada paquete para pedirlo con -t:
				// apt la acepta y deja instalado el del repositorio. La fila que
				// copia el usuario es la de la suite de su .sources (en sid, la
				// detección escribe la de testing), como explica la página.
				if pol, _ := c.Script(ctx, "apt-cache policy "+names[0]); !strings.Contains(pol, " 100 "+TestURL) {
					t.Errorf("%s: el repositorio no tiene prioridad 100:\n%s", names[0], pol)
				}
				suite, err := c.Script(ctx, "sed -n 's/^Suites: //p' "+site.SourcesFile)
				if suite = strings.TrimSpace(suite); err != nil || suite == "" {
					t.Fatalf("suite del .sources: %q (%v)", suite, err)
				}
				if out, err := c.Script(ctx, strings.TrimPrefix(site.OwnInstall(&e.Cfg.Repo, suite, names[0]), "sudo ")+" -y"); err != nil {
					t.Errorf("orden de la página con -t (%s): %v\n%s", suite, err, out)
				}
				out, err = c.Script(ctx, render("remove"))
				if err != nil {
					t.Fatalf("remove: %v", err)
				}
				if strings.Contains(out, TestURL) {
					t.Errorf("remove: apt-get update sigue consultando %s", TestURL)
				}
				mu.Lock()
				t.Logf("%s/%s: %d paquetes", cb.suite.Name, cb.arch, len(names))
				mu.Unlock()
			})
		}
	})
}

// TestE2ESiteApp (specs/011-site-app, T036): debfactory exporta site.json de
// una generación real y la aplicación (aquí fakesite, compilado en la prueba)
// lo lee, comprueba el serial contra la generación vigente y ve todos los
// paquetes publicados.
func TestE2ESiteApp(t *testing.T) {
	ctx := context.Background()
	e := e2eEnv(t)
	st := publishAll(t, ctx, e)
	m, err := site.FromData(e.Cfg, e.Root, st, e.DataDir, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	if err := site.Export(m, site.DataPath(e.DataDir)); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(t.TempDir(), "fakesite")
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", app, "./fakesite").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	out, err := exec.CommandContext(ctx, app, "publish", "--data", e.DataDir).CombinedOutput()
	if err != nil {
		t.Fatalf("fakesite: %v\n%s", err, out)
	}
	var names []string
	for n := range st.Packages {
		names = append(names, n)
	}
	sort.Strings(names)
	want := fmt.Sprintf("site: serial %d, paquetes %s (fakesite)\n", st.Serial, strings.Join(names, " "))
	if string(out) != want {
		t.Errorf("salida de la aplicación:\n%s\nse esperaba:\n%s", out, want)
	}
}
