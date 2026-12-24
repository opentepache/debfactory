package ci

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"debfactory/internal/ci/citest"
	"debfactory/internal/manifest"
)

// Pruebas de la espera de seguridad del detector (specs/016-security-cooldown).
// bob está en 4.3.0; los avisos los sirve el GitHub falso de citest.

const bobGHSA = "GHSA-aaaa-bbbb-cccc"

// bobAdvisory es la respuesta de /security-advisories con un aviso que
// corrige patched.
func bobAdvisory(id, severity, summary, patched string) string {
	b, _ := json.Marshal([]map[string]any{{
		"ghsa_id": id, "severity": severity, "summary": summary, "withdrawn_at": nil,
		"html_url":        "https://github.com/" + bobRepo + "/security/advisories/" + id,
		"vulnerabilities": []map[string]any{{"package": map[string]string{"ecosystem": "rust", "name": "bob"}, "patched_versions": patched}},
	}})
	return string(b)
}

// state lee el estado guardado del detector.
func (f *watchFixture) state() watchState {
	f.t.Helper()
	var st watchState
	data, err := os.ReadFile(filepath.Join(f.temp, "debfactory-watch", "state.json"))
	if err != nil {
		f.t.Fatal(err)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		f.t.Fatal(err)
	}
	return st
}

func (f *watchFixture) advisoryRequests() int {
	n := 0
	for _, r := range f.gh.Requests {
		if strings.HasSuffix(r, "/security-advisories") || strings.HasSuffix(r, " /advisories") {
			n++
		}
	}
	return n
}

// TestWatchSecurityProposes: US1 escenario 1, US2, US3 (FR-001, FR-004,
// FR-009, FR-011, FR-013).
func TestWatchSecurityProposes(t *testing.T) {
	f := newWatchFixture(t)
	f.vars["GITHUB_STEP_SUMMARY"] = filepath.Join(f.temp, "summary.md")
	f.release(bobRepo, "4.3.1", 7, nil)
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "", "XSS | en\nla vista", "v4.3.1"))
	f.mustCycle(Options{})
	f.wantOut("watch: bob 4.3.0 → 4.3.1: pr-abierto #1 (seguridad: "+bobGHSA+") (auto-merge)",
		"watch: ciclo completo; consultas de releases 1 (0 × 304); consultas de avisos 1 (0 × 304)")
	pr := f.openPR()
	if pr.Title != "bob: 4.3.0 → 4.3.1 (seguridad)" {
		t.Errorf("título = %q", pr.Title)
	}
	if len(pr.Labels) != 1 || pr.Labels[0] != "security" {
		t.Errorf("etiquetas = %v", pr.Labels)
	}
	for _, want := range []string{
		"(espera de seguridad de 6 h cumplida)",
		"### Avisos de seguridad\n\n| Aviso | Severidad | Resumen |\n|---|---|---|\n",
		"| [" + bobGHSA + "](https://github.com/" + bobRepo + "/security/advisories/" + bobGHSA + ") | — | XSS \\| en la vista |",
	} {
		if !strings.Contains(pr.Body, want) {
			t.Errorf("falta %q en el cuerpo:\n%s", want, pr.Body)
		}
	}
	// El auto-merge se decide igual que sin avisos (FR-011).
	if !pr.AutoMerge {
		t.Error("el auto-merge no se activó")
	}
	sum, _ := os.ReadFile(f.vars["GITHUB_STEP_SUMMARY"])
	if !strings.Contains(string(sum), "pr-abierto #1 (seguridad: "+bobGHSA+")") ||
		!strings.Contains(string(sum), "consultas de avisos 1 (0 × 304)") {
		t.Errorf("resumen:\n%s", sum)
	}
	// Otro ciclo: PR al día, el aviso se pide con ETag.
	f.mustCycle(Options{Force: true})
	f.wantOut("watch: bob 4.3.0 → 4.3.1: pr-al-día #1", "consultas de avisos 1 (1 × 304)")
}

// TestWatchSecurityNormalUnchanged: una candidata normal se propone igual
// que antes (FR-012): sin marca, sin etiqueta y sin consultar avisos si nada
// espera.
func TestWatchSecurityNormalUnchanged(t *testing.T) {
	f := newWatchFixture(t)
	f.release(bobRepo, "4.4.0", 49, nil)
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "high", "x", "v4.3.1"))
	f.mustCycle(Options{})
	pr := f.openPR()
	if strings.Contains(pr.Title, "seguridad") || len(pr.Labels) != 0 || strings.Contains(pr.Body, "Avisos de seguridad") ||
		!strings.Contains(pr.Body, "(espera de 48 h cumplida)") {
		t.Errorf("PR normal = %q %v\n%s", pr.Title, pr.Labels, pr.Body)
	}
	if n := f.advisoryRequests(); n != 0 {
		t.Errorf("consultas de avisos sin versiones en espera = %d", n)
	}
}

// TestWatchSecurityWaits: la versión de seguridad aún sin 6 h espera, con
// revisión al cumplirse (FR-014, FR-015); la revisión parcial no cuenta como
// ciclo completo.
func TestWatchSecurityWaits(t *testing.T) {
	f := newWatchFixture(t)
	f.release(bobRepo, "4.3.1", 3, nil)
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "medium", "x", "v4.3.1"))
	f.mustCycle(Options{})
	eligible := f.now.Add(3 * time.Hour)
	f.wantOut("watch: bob 4.3.0 → 4.3.1: en-espera (elegible " + fmtTime(eligible) + ", seguridad)")
	st := f.state()
	if !st.Due["bob"].Equal(eligible) {
		t.Errorf("due = %v; se esperaba %v", st.Due["bob"], eligible)
	}
	last := st.LastCycle
	// Una hora después: nada vencido, sin peticiones.
	f.now = f.now.Add(time.Hour)
	before := len(f.gh.Requests)
	f.mustCycle(Options{})
	f.wantOut("ciclo no vencido")
	if len(f.gh.Requests) != before {
		t.Errorf("peticiones sin revisión vencida: %v", f.gh.Requests[before:])
	}
	// Al cumplir la espera: revisión parcial que abre el PR.
	f.now = eligible
	f.mustCycle(Options{})
	f.wantOut("revisión parcial de bob", "watch: bob 4.3.0 → 4.3.1: pr-abierto #1 (seguridad: "+bobGHSA+")",
		"watch: revisión parcial (1 paquetes); consultas de releases 1")
	st = f.state()
	if !st.LastCycle.Equal(last) {
		t.Errorf("last_cycle cambió en la revisión parcial: %v → %v", last, st.LastCycle)
	}
	if _, ok := st.Due["bob"]; ok {
		t.Errorf("due sigue puesto: %v", st.Due)
	}
}

// TestWatchSecurityLateAdvisory: una versión que espera la normal se revisa
// a las 6 h de publicarse; si para entonces hay aviso, se propone (FR-014).
func TestWatchSecurityLateAdvisory(t *testing.T) {
	f := newWatchFixture(t)
	f.release(bobRepo, "4.3.1", 3, nil)
	f.mustCycle(Options{})
	f.wantOut("watch: bob 4.3.0 → 4.3.1: en-espera (elegible " + fmtTime(f.now.Add(45*time.Hour)) + ")")
	due := f.now.Add(3 * time.Hour)
	if st := f.state(); !st.Due["bob"].Equal(due) {
		t.Errorf("due = %v; se esperaba %v", st.Due["bob"], due)
	}
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "low", "x", "4.3.1"))
	f.now = due
	f.mustCycle(Options{})
	f.wantOut("watch: bob 4.3.0 → 4.3.1: pr-abierto #1 (seguridad: " + bobGHSA + ")")
	// Sin aviso nuevo, la siguiente revisión es la de la espera normal.
}

// TestWatchSecuritySeries: la regla de serie (FR-001): la corregida y sus
// parches posteriores usan la espera corta; otra serie, la normal.
func TestWatchSecuritySeries(t *testing.T) {
	f := newWatchFixture(t)
	f.release(bobRepo, "4.3.1", 9, nil)
	f.release(bobRepo, "4.3.2", 7, nil)
	f.release(bobRepo, "4.4.0", 7, nil)
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "high", "x", "v4.3.1"))
	f.mustCycle(Options{})
	f.wantOut("watch: bob 4.3.0 → 4.3.2: pr-abierto #1 (seguridad: " + bobGHSA + ")")
	if st := f.state(); !st.Due["bob"].Equal(f.now.Add(41 * time.Hour)) {
		t.Errorf("due = %v", st.Due["bob"])
	}
}

// TestWatchSecurityLabelTransitions: FR-010. Seguridad → normal quita la
// etiqueta y la marca; normal → seguridad las pone.
func TestWatchSecurityLabelTransitions(t *testing.T) {
	f := newWatchFixture(t)
	f.release(bobRepo, "4.3.1", 7, nil)
	f.release(bobRepo, "4.4.0", 1, nil)
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "high", "x", "v4.3.1"))
	f.mustCycle(Options{})
	if pr := f.openPR(); len(pr.Labels) != 1 {
		t.Fatalf("etiquetas = %v", pr.Labels)
	}
	// 48 h después, 4.4.0 (otra serie) es la candidata normal.
	f.now = f.now.Add(48 * time.Hour)
	f.mustCycle(Options{})
	f.wantOut("watch: bob 4.3.0 → 4.4.0: pr-actualizado #1")
	pr := f.openPR()
	if len(pr.Labels) != 0 || strings.Contains(pr.Title, "seguridad") || strings.Contains(pr.Body, "Avisos de seguridad") {
		t.Errorf("seguridad → normal: %q %v", pr.Title, pr.Labels)
	}
	// 4.4.1 corrige un aviso nuevo: vuelve a ser de seguridad.
	f.release(bobRepo, "4.4.1", 7, nil)
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory("GHSA-dddd-eeee-ffff", "critical", "y", "v4.4.1"))
	f.mustCycle(Options{Force: true})
	f.wantOut("watch: bob 4.3.0 → 4.4.1: pr-actualizado #1 (seguridad: GHSA-dddd-eeee-ffff)")
	pr = f.openPR()
	if len(pr.Labels) != 1 || pr.Title != "bob: 4.3.0 → 4.4.1 (seguridad)" {
		t.Errorf("normal → seguridad: %q %v", pr.Title, pr.Labels)
	}
}

// TestWatchSecurityPRUpToDate: un PR al día no gana la etiqueta aunque
// aparezca un aviso (se actualiza solo con una candidata nueva).
func TestWatchSecurityPRUpToDate(t *testing.T) {
	f := newWatchFixture(t)
	f.release(bobRepo, "4.4.0", 49, nil)
	f.mustCycle(Options{})
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "high", "x", "v4.4.0"))
	f.mustCycle(Options{Force: true})
	f.wantOut("watch: bob 4.3.0 → 4.4.0: pr-al-día #1")
	if pr := f.openPR(); len(pr.Labels) != 0 {
		t.Errorf("etiquetas = %v", pr.Labels)
	}
}

// TestWatchSecurityErrors: FR-008. Un error deja la espera normal, se anota
// y abre el issue del ciclo; el límite solo se anota; un 404 es sin avisos.
func TestWatchSecurityErrors(t *testing.T) {
	t.Run("error", func(t *testing.T) {
		f := newWatchFixture(t)
		f.release(bobRepo, "4.3.1", 7, nil)
		f.gh.FailPrefix = "/repos/" + bobRepo + "/security-advisories"
		if err := f.cycle(Options{}); err == nil {
			t.Fatal("el ciclo no falló")
		}
		f.wantOut("watch: bob 4.3.0 → 4.3.1: en-espera (elegible " + fmtTime(f.now.Add(41*time.Hour)) + "); avisos: error (")
		is := f.gh.OpenIssues()
		if len(is) != 1 || !strings.Contains(is[0].Body, "avisos de seguridad (repo:"+bobRepo+")") {
			t.Errorf("issues = %+v", is)
		}
		if len(f.gh.OpenPRs()) != 0 {
			t.Error("se abrió un PR pese al error")
		}
	})
	t.Run("sin presupuesto", func(t *testing.T) {
		f := newWatchFixture(t)
		f.release(bobRepo, "4.3.1", 7, nil)
		f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "high", "x", "v4.3.1"))
		// 502: la lista de PRs y los releases; los avisos ya tocarían la reserva.
		f.gh.SetRate(appToken, 502)
		f.mustCycle(Options{})
		f.wantOut("watch: bob 4.3.0 → 4.3.1: en-espera (elegible " + fmtTime(f.now.Add(41*time.Hour)) + "); avisos: sin presupuesto")
		if len(f.gh.OpenIssues()) != 0 || f.advisoryRequests() != 0 {
			t.Errorf("issues %v, consultas %d", f.gh.OpenIssues(), f.advisoryRequests())
		}
	})
	t.Run("404", func(t *testing.T) {
		f := newWatchFixture(t)
		f.release(bobRepo, "4.3.1", 7, nil)
		f.gh.FailPrefix = "" // sin avisos configurados: el falso responde []
		f.gh.RepoAdvisories = map[string]string{}
		f.mustCycle(Options{})
		f.wantOut("watch: bob 4.3.0 → 4.3.1: en-espera (elegible " + fmtTime(f.now.Add(41*time.Hour)) + ")")
	})
}

// TestWatchSecurityGlobalDB: con watch.advisory_db se consultan también los
// avisos revisados de la base global (FR-002, FR-003).
func TestWatchSecurityGlobalDB(t *testing.T) {
	f := newWatchFixture(t)
	f.commitMain(manifest.DirPath("bob"), func(s string) string {
		return strings.Replace(s, "watch:", "watch:\n  advisory_db: {ecosystem: rust, package: bob-nvim}", 1)
	})
	f.release(bobRepo, "4.3.1", 7, nil)
	b, _ := json.Marshal([]map[string]any{{
		"ghsa_id": "GHSA-gggg-hhhh-iiii", "type": "reviewed", "severity": "high", "summary": "z",
		"html_url": "https://github.com/advisories/GHSA-gggg-hhhh-iiii", "withdrawn_at": nil,
		"vulnerabilities": []map[string]any{{"package": map[string]string{"ecosystem": "rust", "name": "bob-nvim"}, "first_patched_version": "4.3.1"}},
	}})
	f.gh.SetGlobalAdvisories("rust", "bob-nvim", string(b))
	f.mustCycle(Options{})
	f.wantOut("watch: bob 4.3.0 → 4.3.1: pr-abierto #1 (seguridad: GHSA-gggg-hhhh-iiii)", "consultas de avisos 2 (0 × 304)")
}

// TestWatchSecurityLabelFails: si no se puede poner la etiqueta, el PR queda
// abierto (título y tabla ya lo marcan) y el ciclo registra el error.
func TestWatchSecurityLabelFails(t *testing.T) {
	f := newWatchFixture(t)
	f.release(bobRepo, "4.3.1", 7, nil)
	f.gh.SetRepoAdvisories(bobRepo, bobAdvisory(bobGHSA, "high", "x", "v4.3.1"))
	f.gh.FailPrefix = "/repos/" + citest.Repo + "/issues/1/labels"
	if err := f.cycle(Options{}); err == nil {
		t.Fatal("el ciclo no falló")
	}
	pr := f.openPR()
	if pr.Title != "bob: 4.3.0 → 4.3.1 (seguridad)" || len(pr.Labels) != 0 {
		t.Errorf("PR = %q %v", pr.Title, pr.Labels)
	}
	if is := f.gh.OpenIssues(); len(is) != 1 || !strings.Contains(is[0].Body, "no se pudo poner la etiqueta security al PR #1") {
		t.Errorf("issues = %+v", is)
	}
}
