package forge

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAttestations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/attestations/sha256:aa":
			w.Write([]byte(`{"attestations":[{"bundle":{"a":1}},{"bundle":null}]}`))
		case "/repos/o/r/attestations/sha256:bb":
			http.Error(w, `{"message":"Not Found"}`, 404)
		default:
			http.Error(w, `{"message":"x"}`, 502)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL, "o/r", "t")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if b, err := c.Attestations(ctx, "o/r", "aa"); err != nil || len(b) != 1 || string(b[0]) != `{"a":1}` {
		t.Errorf("con atestación: %s, %v", b, err)
	}
	if b, err := c.Attestations(ctx, "o/r", "bb"); err != nil || b != nil {
		t.Errorf("sin atestación: %s, %v", b, err)
	}
	// Un fallo de la API MUST NOT parecer "sin atestación".
	if _, err := c.Attestations(ctx, "o/r", "cc"); err == nil || !transient(err) {
		t.Errorf("502: %v", err)
	}
	if _, err := c.Attestations(ctx, "../x", "aa"); err == nil {
		t.Error("repositorio inválido aceptado")
	}
}
