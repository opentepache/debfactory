//go:build integration

package ci

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"debfactory/internal/report"
	"debfactory/internal/site"
)

// TestCISite recorre el paso site (specs/006-repo-website, US3; specs/011):
// cada ejecución exporta site.json de la generación vigente y lo entrega a
// opentepache-site, también sin nada que publicar; un fallo del sitio se
// notifica sin afectar a la publicación y el siguiente run lo repara; retire,
// refresh y site lo mantienen al día.
func TestCISite(t *testing.T) {
	f := newMainFixture(t)
	model := func() *site.Model {
		t.Helper()
		data, err := os.ReadFile(f.published)
		if err != nil {
			t.Fatalf("la aplicación no recibió site.json: %v\n%s", err, f.out.String())
		}
		var m site.Model
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return &m
	}
	versions := func(m *site.Model, name string) []string {
		var vs []string
		for _, p := range m.Packages {
			if p.Name == name {
				for _, v := range p.Versions {
					vs = append(vs, v.Version)
				}
			}
		}
		return vs
	}

	if err := f.main(); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if !strings.Contains(f.out.String(), "site: serial 1 publicado (opentepache-site falso)") {
		t.Errorf("salida:\n%s", f.out.String())
	}
	if m := model(); m.Serial != 1 || !slices.Contains(versions(m, "fnm"), "1.39.0-0~tepache1") {
		t.Errorf("site.json: serial %d, fnm %v", m.Serial, versions(m, "fnm"))
	}

	// Sin nada que publicar (y con el PR de estado todavía sin integrar), la
	// aplicación corre igual: es ella quien decide que no hay nada que subir.
	os.Remove(f.published)
	if err := f.main(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "ci: nada que publicar") || model().Serial != 1 {
		t.Errorf("sin cambios:\n%s", f.out.String())
	}
	f.mergeStatePR()

	// Fallo del paso site: la publicación de fnm queda hecha y se notifica.
	f.bump("fnm")
	os.Remove(f.published)
	TestHookSite = func() error { return errors.New("disco lleno") }
	err := f.main()
	TestHookSite = nil
	if err == nil || !strings.Contains(err.Error(), "site: disco lleno") {
		t.Fatalf("se esperaba el fallo del sitio: %v", err)
	}
	if f.state().Serial != 2 || f.g.RemoteBranch("debfactory/state") == "" {
		t.Errorf("la publicación debía completarse (serial %d)", f.state().Serial)
	}
	if _, err := os.Stat(f.published); err == nil {
		t.Error("la aplicación no debía correr tras el fallo")
	}
	if !siteIssue(f) {
		t.Errorf("falta la notificación del sitio: %+v", f.gh.OpenIssues())
	}

	// El siguiente run lo repara, aunque no haya nada que publicar.
	if err := f.main(); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if m := model(); m.Serial != 2 || !slices.Contains(versions(m, "fnm"), "1.39.0-0~tepache2") {
		t.Errorf("el sitio no se puso al día: serial %d, fnm %v", m.Serial, versions(m, "fnm"))
	}
	if siteIssue(f) {
		t.Error("el issue del sitio debía cerrarse")
	}
	f.mergeStatePR()

	// retire quita la versión del sitio.
	if err := f.dispatch("retire", Options{Package: "fnm", Version: "1.39.0-0~tepache1", Reason: "prueba"}, time.Time{}); err != nil {
		t.Fatalf("retire: %v\n%s", err, f.out.String())
	}
	if slices.Contains(versions(model(), "fnm"), "1.39.0-0~tepache1") {
		t.Error("la versión retirada sigue en el sitio")
	}
	f.mergeStatePR()

	// refresh vuelve a entregar el sitio.
	os.Remove(f.published)
	if err := f.dispatch("refresh", Options{}, time.Time{}); err != nil {
		t.Fatalf("refresh: %v\n%s", err, f.out.String())
	}
	model()

	// site solo entrega el sitio: la generación, InRelease, state.yaml y la
	// auditoría no cambian.
	os.Remove(f.published)
	remote := f.cfg.Repo.Destinations["ci-local"].Remote
	inRelease, _ := os.ReadFile(filepath.Join(remote, "dists", "trixie", "InRelease"))
	serial := f.state().Serial
	state, _ := os.ReadFile(filepath.Join(f.data, "ci", "state.yaml"))
	audit, _ := os.ReadFile(filepath.Join(f.data, "ci", "audit.jsonl"))
	if err := f.dispatch("site", Options{}, time.Time{}); err != nil {
		t.Fatalf("site: %v\n%s", err, f.out.String())
	}
	if model().Serial != serial {
		t.Error("site no entregó la generación vigente")
	}
	inRelease2, _ := os.ReadFile(filepath.Join(remote, "dists", "trixie", "InRelease"))
	state2, _ := os.ReadFile(filepath.Join(f.data, "ci", "state.yaml"))
	audit2, _ := os.ReadFile(filepath.Join(f.data, "ci", "audit.jsonl"))
	if string(inRelease) != string(inRelease2) || len(inRelease) == 0 || f.state().Serial != serial ||
		string(state) != string(state2) || string(audit) != string(audit2) {
		t.Error("site cambió la generación, los índices, state.yaml o la auditoría")
	}
}

// siteIssue indica si hay un issue abierto de la etapa site.
func siteIssue(f *mainFixture) bool {
	for _, is := range f.gh.OpenIssues() {
		if strings.Contains(is.Title, "en "+string(report.Site)) {
			return true
		}
	}
	return false
}

// TestCISiteDisabled: con site.enabled: false no se genera ni se sube nada.
func TestCISiteDisabled(t *testing.T) {
	f := newMainFixture(t)
	f.cfg.Site.Enabled = false
	if err := f.main(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.published); err == nil || strings.Contains(f.out.String(), "site:") {
		t.Error("el sitio no debía generarse")
	}
}

// TestCISiteApp (specs/011-site-app, T031): el paso site exporta
// site.json de la generación vigente y ejecuta la aplicación. Si falla, el
// paquete queda publicado, la ejecución termina con error y se abre el issue
// site; la siguiente ejecución que pasa lo cierra. ci site sigue el mismo
// camino (FR-011).
func TestCISiteApp(t *testing.T) {
	f := newMainFixture(t)
	calls := filepath.Join(t.TempDir(), "calls")
	fail := filepath.Join(t.TempDir(), "fail")
	// Comprueba que site.json existe y describe la generación vigente, como la
	// aplicación real (código 4 si no).
	f.cfg.Site.App = fakeApp(t, `d="$3"
echo x >> `+calls+`
s=$(sed -n 's/^  "serial": \([0-9]*\),$/\1/p' "$d/site/site.json")
g=$(sed -n 's/.*"serial": *\([0-9]*\).*/\1/p' "$d/public/$(readlink "$d/public/current").json")
[ -n "$s" ] && [ "$s" = "$g" ] || { echo "opentepache-site: site.json $s, generación $g" >&2; exit 4; }
if [ -f `+fail+` ]; then echo "opentepache-site: r2: rclone: sin red" >&2; exit 1; fi
echo "site: serial $s, 18 páginas, 20 KB la mayor; ci-local: subidas 5, borradas 0 (opentepache-site 1.0.0)"`)
	ncalls := func() int {
		data, _ := os.ReadFile(calls)
		return strings.Count(string(data), "x")
	}

	if err := f.main(); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if ncalls() != 1 || !strings.Contains(f.out.String(), "site: serial 1, 18 páginas, 20 KB la mayor; ci-local: subidas 5, borradas 0 (opentepache-site 1.0.0)") {
		t.Fatalf("la aplicación no corrió o su resumen no llegó al log:\n%s", f.out.String())
	}
	f.mergeStatePR()

	// Falla la aplicación: fnm queda publicado y se notifica.
	os.WriteFile(fail, nil, 0o644)
	f.bump("fnm")
	err := f.main()
	if err == nil || !strings.Contains(err.Error(), "opentepache-site (código 1): opentepache-site: r2: rclone: sin red") {
		t.Fatalf("se esperaba el fallo del sitio: %v\n%s", err, f.out.String())
	}
	if f.state().Serial != 2 {
		t.Errorf("la publicación debía completarse (serial %d)", f.state().Serial)
	}
	if !siteIssue(f) {
		t.Errorf("falta la notificación del sitio: %+v", f.gh.OpenIssues())
	}
	f.mergeStatePR()

	// ci site con la aplicación arreglada: pasa y cierra el issue.
	os.Remove(fail)
	if err := f.dispatch("site", Options{}, time.Time{}); err != nil {
		t.Fatalf("site: %v\n%s", err, f.out.String())
	}
	if siteIssue(f) {
		t.Error("el issue del sitio debía cerrarse")
	}
	if !strings.Contains(f.out.String(), "site: serial 2, ") {
		t.Errorf("ci site no exportó la generación vigente:\n%s", f.out.String())
	}
}
