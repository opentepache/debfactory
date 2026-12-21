package forge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Respuestas reales recortadas (gohugoio/hugo, 2026-12-16).
const (
	repoAdvJSON = `[
 {"ghsa_id":"GHSA-cr4m-55q6-j7x8","severity":"medium","summary":"Stored XSS via control characters",
  "html_url":"https://github.com/gohugoio/hugo/security/advisories/GHSA-cr4m-55q6-j7x8","withdrawn_at":null,
  "vulnerabilities":[{"package":{"ecosystem":"go","name":"github.com/gohugoio/hugo"},"patched_versions":"v0.172.3"}]},
 {"ghsa_id":"GHSA-3gh5-7438-xc5j","severity":"low","summary":"Shortcode output bypasses sanitizing",
  "html_url":"https://github.com/gohugoio/hugo/security/advisories/GHSA-3gh5-7438-xc5j","withdrawn_at":"2026-12-06T00:00:00Z",
  "vulnerabilities":[{"package":{"ecosystem":"go","name":"github.com/gohugoio/hugo"},"patched_versions":">= 0.171.1, 0.170.3"}]}
]`
	globalAdvJSON = `[
 {"ghsa_id":"GHSA-4whp-jx7j-xvrm","type":"reviewed","severity":"medium","summary":"Stored cross-site scripting",
  "html_url":"https://github.com/advisories/GHSA-4whp-jx7j-xvrm","withdrawn_at":null,
  "vulnerabilities":[
   {"package":{"ecosystem":"go","name":"github.com/gohugoio/hugo"},"first_patched_version":"0.170.0"},
   {"package":{"ecosystem":"npm","name":"hugo-bin"},"first_patched_version":"9.9.9"}]}
]`
)

// TestRepoAdvisories: ruta y parámetros de research D1, ETag, 404 = sin
// avisos y parseo de las versiones corregidas y de withdrawn_at.
func TestRepoAdvisories(t *testing.T) {
	const etag = `"adv1"`
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/gohugoio/hugo/security-advisories" ||
			r.URL.RawQuery != "state=published&sort=published&direction=desc&per_page=100" {
			t.Errorf("ruta = %s", r.URL)
		}
		if status != 0 {
			w.WriteHeader(status)
			w.Write([]byte(`{"message":"x"}`))
			return
		}
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Write([]byte(repoAdvJSON))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "o/r", token)
	ctx := context.Background()
	body, got, nm, err := c.RepoAdvisories(ctx, "gohugoio/hugo", "")
	if err != nil || nm || got != etag {
		t.Fatalf("primera: %v %q %v", err, got, nm)
	}
	as, err := ParseRepoAdvisories(body)
	if err != nil || len(as) != 2 {
		t.Fatalf("avisos = %+v %v", as, err)
	}
	a := as[0]
	if a.ID != "GHSA-cr4m-55q6-j7x8" || a.Severity != "medium" || a.Withdrawn || !slices.Equal(a.Patched, []string{"0.172.3"}) ||
		!strings.HasSuffix(a.URL, "/GHSA-cr4m-55q6-j7x8") {
		t.Errorf("aviso 0 = %+v", a)
	}
	if b := as[1]; !b.Withdrawn || !slices.Equal(b.Patched, []string{"0.171.1", "0.170.3"}) {
		t.Errorf("aviso 1 = %+v", b)
	}
	if _, _, nm, err := c.RepoAdvisories(ctx, "gohugoio/hugo", etag); err != nil || !nm {
		t.Errorf("condicional: %v %v", err, nm)
	}
	status = http.StatusNotFound
	if body, _, _, err := c.RepoAdvisories(ctx, "gohugoio/hugo", ""); err != nil || string(body) != "[]" {
		t.Errorf("404 = %q %v; se esperaba sin avisos", body, err)
	}
	status = http.StatusInternalServerError
	if _, _, _, err := c.RepoAdvisories(ctx, "gohugoio/hugo", ""); err == nil || IsRateLimit(err) {
		t.Errorf("500 = %v; se esperaba un error", err)
	}
	if _, _, _, err := c.RepoAdvisories(ctx, "../x", ""); err == nil {
		t.Error("repositorio inválido aceptado")
	}
	if _, err := ParseRepoAdvisories([]byte("{")); err == nil {
		t.Error("JSON roto aceptado")
	}
}

// TestGlobalAdvisories: solo avisos revisados del paquete pedido y solo sus
// versiones corregidas.
func TestGlobalAdvisories(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/advisories" || q.Get("type") != "reviewed" || q.Get("ecosystem") != "go" ||
			q.Get("affects") != "github.com/gohugoio/hugo" || q.Get("per_page") != "100" {
			t.Errorf("ruta = %s", r.URL)
		}
		w.Write([]byte(globalAdvJSON))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "o/r", token)
	body, _, _, err := c.GlobalAdvisories(context.Background(), "go", "github.com/gohugoio/hugo", "")
	if err != nil {
		t.Fatal(err)
	}
	as, err := ParseGlobalAdvisories(body, "go", "github.com/gohugoio/hugo")
	if err != nil || len(as) != 1 || !slices.Equal(as[0].Patched, []string{"0.170.0"}) {
		t.Fatalf("avisos = %+v %v", as, err)
	}
	if _, _, _, err := c.GlobalAdvisories(context.Background(), "go", "dos palabras", ""); err == nil {
		t.Error("paquete inválido aceptado")
	}
}

// TestLabels: AddLabels y RemoveLabel por la API de issues; quitar una
// etiqueta que el PR no tiene no es un error.
func TestLabels(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(b))
		if r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/ausente") {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"message":"Label does not exist"}`))
			return
		}
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "o/r", token)
	ctx := context.Background()
	if err := c.AddLabels(ctx, 7, []string{"security"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveLabel(ctx, 7, "security"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveLabel(ctx, 7, "ausente"); err != nil {
		t.Errorf("quitar una etiqueta ausente: %v", err)
	}
	var body map[string][]string
	json.Unmarshal([]byte(strings.SplitN(got[0], " ", 3)[2]), &body)
	if !strings.HasPrefix(got[0], "POST /repos/o/r/issues/7/labels ") || !slices.Equal(body["labels"], []string{"security"}) ||
		!strings.HasPrefix(got[1], "DELETE /repos/o/r/issues/7/labels/security") {
		t.Errorf("peticiones = %q", got)
	}
}
