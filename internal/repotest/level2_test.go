//go:build e2e

package repotest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"debfactory/internal/build"
	"debfactory/internal/config"
	"debfactory/internal/fetch"
	"debfactory/internal/installtest"
	"debfactory/internal/manifest"
	"debfactory/internal/repo"
	"debfactory/internal/report"
	"debfactory/internal/testutil"
)

// level2Fixture es el paquete de prueba de nivel 2 (specs/008-source-builds,
// research D14).
var level2Fixture = filepath.Join(realRoot, "testdata", "fixtures", "level2")

// level2Suites son las suites que el manifiesto de prueba no excluye, con
// la dependencia de OpenSSL que debe tener su binario (SC-001).
var level2Suites = map[string]string{"bookworm": "libssl3 ", "trixie": "libssl3t64 ", "noble": "libssl3t64 "}

// level2Env prepara una raíz con la configuración de testdata/project y solo
// el paquete de prueba, y un "GitHub" local que sirve su tarball.
func level2Env(t *testing.T) *build.Env { return level2EnvFrom(t, level2Fixture) }

// level2EnvFrom es level2Env con otro fixture. Solo github.com y la API de
// releases van al servidor local, que sirve el tarball de tepache-hello (de
// level2Fixture) y el <nombre>-1.0.0.tar.gz que traiga el fixture (p. ej.
// tepache-hello-go, specs/013); el resto (ziglang.org, dl.google.com,
// proxy.golang.org) va a la red real.
func level2EnvFrom(t *testing.T, fixture string) *build.Env {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"config", "docs"} {
		copyDir(t, filepath.Join(testutil.ProjectRoot(), d), filepath.Join(root, d))
	}
	pk := filepath.Join(root, "packages")
	copyDir(t, fixture, pk)
	os.RemoveAll(filepath.Join(pk, "src"))
	tarballs := map[string][]byte{}
	read := func(dir, name string) {
		b, err := os.ReadFile(filepath.Join(dir, name+"-1.0.0.tar.gz"))
		if err != nil {
			t.Fatal(err)
		}
		tarballs["/opentepache/"+name+"/archive/refs/tags/v1.0.0.tar.gz"] = b
		os.Remove(filepath.Join(pk, name+"-1.0.0.tar.gz"))
	}
	read(level2Fixture, "tepache-hello")
	extra, _ := filepath.Glob(filepath.Join(fixture, "*-1.0.0.tar.gz"))
	for _, f := range extra {
		read(fixture, strings.TrimSuffix(filepath.Base(f), "-1.0.0.tar.gz"))
	}
	rules, _ := filepath.Glob(filepath.Join(pk, "*", "debian", "rules"))
	for _, r := range rules {
		os.Chmod(r, 0o755)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := tarballs[r.URL.Path]; ok && r.Host == "github.com" {
			w.Write(b)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/repos/opentepache/") {
			w.Write([]byte(`{"published_at":"2026-01-01T00:00:00Z"}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	cfg, err := config.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	w := captureWriter{testWriter{t}}
	e := &build.Env{Root: root, Workdir: t.TempDir(), Cfg: cfg,
		Fetcher: fetch.New(filepath.Join(os.TempDir(), "debfactory-e2e-l2-cache"), 10*time.Minute, githubOnly{testutil.Redirect{Server: srv}}),
		Out:     &report.Printer{Out: w, Err: w}}
	e.Defaults()
	e.GitHub = &fetch.GitHub{Client: srv.Client(), API: srv.URL}
	return e
}

// githubOnly manda github.com al servidor local y lo demás a la red.
type githubOnly struct{ local http.RoundTripper }

func (g githubOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "github.com" {
		return g.local.RoundTrip(r)
	}
	return http.DefaultTransport.RoundTrip(r)
}

// TestE2ELevel2 recorre el nivel 2 de punta a punta con contenedores reales
// (specs/008-source-builds):
//   - US1, SC-001: tepache-hello se compila por separado para cada suite y
//     arquitectura, dos veces con el mismo resultado; cada binario depende
//     del OpenSSL de su suite y pasa la prueba de instalación y de ciclo de
//     vida en su suite;
//   - US2, SC-002: se publica con su paquete fuente; en un contenedor limpio
//     de cada suite y arquitectura, apt-get install instala la versión con el
//     sufijo de la suite y el binario funciona;
//   - US3, SC-003: siguiendo docs/recompilar-nivel2.md (apt-get source,
//     build-dep, dpkg-buildpackage) se obtiene el mismo .deb que el publicado.
//
// Desde specs/010 (FR-017), arm64 se prueba en una sola suite: un escenario
// con todas las suites en amd64 y otro con arm64Suite en las dos
// arquitecturas (compilar arm64 emulado era la mayor parte del tiempo).
func TestE2ELevel2(t *testing.T) {
	t.Run("amd64", func(t *testing.T) { level2Scenario(t, "", true) })
	t.Run(arm64Suite, func(t *testing.T) { level2Scenario(t, arm64Suite, false) })
}

// level2Scenario recorre el nivel 2 en las suites de la configuración (o solo
// en suite) y en amd64 (amd64Only) o en todas las arquitecturas.
func level2Scenario(t *testing.T, suite string, amd64Only bool) {
	ctx := context.Background()
	e := level2Env(t)
	manPath := filepath.Join(e.Root, "packages", "tepache-hello.yaml")
	man, err := os.ReadFile(manPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(man)
	if suite != "" {
		// Solo esa suite: la configuración ya no tiene las demás y el
		// manifiesto no puede excluir suites que no existen.
		var keep []config.Suite
		for _, s := range e.Cfg.Suites {
			if s.Name == suite {
				keep = append(keep, s)
			}
		}
		e.Cfg.Suites = keep
		text = text[:strings.Index(text, "exclude:")]
	}
	if amd64Only {
		text = strings.Replace(text, "exclude:\n", "exclude:\n  arches:\n    arm64: los E2E prueban arm64 en una sola suite (specs/010, FR-017)\n", 1)
	}
	if err := os.WriteFile(manPath, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := e.Build(ctx, "tepache-hello", build.Options{}); err != nil {
		t.Fatal(err)
	}
	built := time.Since(start)
	m, err := manifest.Validate(e.Root, e.Cfg, "tepache-hello")
	if err != nil {
		t.Fatal(err)
	}
	suites := build.Level2Suites(e.Cfg, m)
	arches := m.Arches(e.Cfg.Arches)
	for _, s := range suites {
		dep, ok := level2Suites[s.Name]
		if !ok {
			t.Fatalf("suite inesperada %s", s.Name)
		}
		for _, arch := range arches {
			deb := filepath.Join(e.Root, "dist", build.Level2Base(m, s, arch)+".deb")
			out, err := exec.Command("dpkg-deb", "-f", deb, "Depends", "Version").CombinedOutput()
			if err != nil {
				t.Fatalf("dpkg-deb -f %s: %v\n%s", deb, err, out)
			}
			if !strings.Contains(string(out), dep) || !strings.Contains(string(out), m.SuiteVersion(s.Level2Suffix)) {
				t.Errorf("%s/%s: se esperaba %q y la versión con sufijo:\n%s", s.Name, arch, dep, out)
			}
		}
	}
	lim := installtest.NewLimiter(4)
	for _, arch := range arches {
		if _, err := installtest.TestPackage(ctx, e.Root, e.Cfg, m, arch, installtest.Options{Limiter: lim}, e.Out); err != nil {
			t.Fatal(err)
		}
	}
	tested := time.Since(start)

	// US2: publicar en un repositorio de prueba y servirlo.
	rcfg := *e.Cfg
	home, master, sub := testutil.TestKey(t)
	rcfg.Repo.Signing.Masters, rcfg.Repo.Signing.Subkey = []string{master}, sub
	data := t.TempDir()
	if err := os.Symlink(home, filepath.Join(data, "gnupg")); err != nil {
		t.Fatal(err)
	}
	re := &repo.Env{Root: e.Root, DataDir: data, Cfg: &rcfg, Out: e.Out}
	if err := re.Publish(ctx, []string{"tepache-hello"}, nil, false); err != nil {
		t.Fatal(err)
	}
	serveCurrent(t, ctx, re)
	user := guide(t, re)
	rebuild, err := Blocks(filepath.Join(e.Root, "docs", "recompilar-nivel2.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"srcadd", "source", "builddeps", "toolchain", "rebuild", "compare"} {
		if rebuild[step] == "" {
			t.Fatalf("docs/recompilar-nivel2.md sin el bloque %s", step)
		}
	}

	sem := make(chan struct{}, 4)
	t.Run("matriz", func(t *testing.T) {
		for _, s := range suites {
			for _, arch := range arches {
				t.Run(s.Name+"-"+arch, func(t *testing.T) {
					t.Parallel()
					sem <- struct{}{}
					defer func() { <-sem }()
					t0 := time.Now()
					c, err := StartClient(ctx, s, arch)
					if err != nil {
						t.Fatal(err)
					}
					defer c.Close()
					addRepo(t, ctx, c, re, user)
					run := func(step, block string) string {
						t.Helper()
						out, err := c.Script(ctx, Render(block, rcfg.Repo.URL, TestURL, nil))
						if err != nil {
							t.Fatalf("%s: %v", step, err)
						}
						return out
					}
					run("install", "apt-get install -y tepache-hello")
					got, err := c.Installed(ctx, "tepache-hello")
					if want := m.SuiteVersion(s.Level2Suffix); err != nil || got["tepache-hello"] != want {
						t.Fatalf("instalada %q, se esperaba %s (%v)", got["tepache-hello"], want, err)
					}
					if out := run("run", "tepache-hello"); !strings.Contains(out, "OpenSSL") {
						t.Errorf("tepache-hello: %s", out)
					}
					// US3: la guía de recompilación, tal cual. En arm64 (una sola
					// suite, emulada) no se repite: los pasos son los mismos que en
					// amd64, que la recorre en todas las suites, y la doble
					// compilación ya comprueba que arm64 es reproducible
					// (specs/010, FR-017; ~5 min menos).
					if arch == "arm64" {
						t.Logf("%s/%s: instalar %s", s.Name, arch, time.Since(t0).Round(time.Second))
						return
					}
					for _, step := range []string{"srcadd", "source", "builddeps", "toolchain", "rebuild"} {
						run(step, rebuild[step])
					}
					if out := run("compare", rebuild["compare"]); !strings.Contains(out, "idéntico al publicado") {
						t.Errorf("la recompilación no dio el mismo .deb:\n%s", out)
					}
					t.Logf("%s/%s: instalar y recompilar %s", s.Name, arch, time.Since(t0).Round(time.Second))
				})
			}
		}
	})
	t.Logf("compilación (%d suites × %d arquitecturas × 2): %s; con pruebas: %s; total: %s", len(suites), len(arches),
		built.Round(time.Second), tested.Round(time.Second), time.Since(start).Round(time.Second))
}
