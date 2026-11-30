package repo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"debfactory/internal/config"
	"debfactory/internal/fetch"
)

// TestFetchPublishedDeb (specs/010, T010): baja el .deb publicado buscando
// su Filename por sha256 y lo comprueba contra el estado; un .deb alterado o
// una versión sin publicar fallan con un error claro.
func TestFetchPublishedDeb(t *testing.T) {
	deb := []byte("contenido del .deb")
	sha := fetch.SHA256(deb)
	served := map[string][]byte{
		"/dists/trixie/main/binary-amd64/Packages": []byte("Package: otro\nFilename: pool/main/o/otro/otro.deb\nSHA256: " +
			strings.Repeat("1", 64) + "\n\nPackage: bob\nVersion: 4.3.0-0~tepache1\nFilename: pool/main/b/bob/bob_4.3.0-0~tepache1_amd64.deb\nSHA256: " +
			sha + "\n"),
		"/pool/main/b/bob/bob_4.3.0-0~tepache1_amd64.deb": deb,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := served[r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	cfg := &config.Config{Repo: config.RepoConfig{URL: srv.URL, Component: "main"}}
	st := &State{Packages: map[string][]Published{"bob": {{Version: "4.3.0-0~tepache1", Suites: []string{"trixie"},
		Debs: map[string]string{"amd64": sha}}}}}
	ctx := context.Background()
	dir := t.TempDir()
	p, err := FetchPublishedDeb(ctx, srv.Client(), cfg, st, "bob", "4.3.0-0~tepache1", "amd64", dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != string(deb) || !strings.HasSuffix(p, "bob_4.3.0-0~tepache1_amd64.deb") {
		t.Errorf("%s: %q", p, b)
	}
	if _, err := FetchPublishedDeb(ctx, srv.Client(), cfg, st, "bob", "9.9.9-0~tepache1", "amd64", dir); err == nil ||
		!strings.Contains(err.Error(), "no está publicado") {
		t.Errorf("versión sin publicar: %v", err)
	}
	served["/pool/main/b/bob/bob_4.3.0-0~tepache1_amd64.deb"] = []byte("alterado")
	if _, err := FetchPublishedDeb(ctx, srv.Client(), cfg, st, "bob", "4.3.0-0~tepache1", "amd64", dir); err == nil ||
		!strings.Contains(err.Error(), sha) {
		t.Errorf(".deb alterado: %v", err)
	}
}
