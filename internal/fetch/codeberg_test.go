package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestCodeberg: la fecha del tag (SOURCE_DATE_EPOCH), la lista de tags y el
// error de un tag inexistente, contra una API de Forgejo simulada.
func TestCodeberg(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/repos/ziglang/zig/tags/0.17.1":
			w.Write([]byte(`{"name":"0.17.1","commit":{"sha":"be248cc1fd","created":"2026-11-02T17:50:51+01:00"}}`))
		case "/repos/ziglang/zig/tags?limit=50":
			w.Write([]byte(`[{"name":"0.17.1","commit":{"created":"2026-11-02T17:50:51+01:00"}},
				{"name":"0.17.0","commit":{"created":"2026-10-01T14:58:17-07:00"}}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cb := &Codeberg{API: srv.URL}
	ctx := context.Background()

	rel, err := cb.Release(ctx, "ziglang/zig", "0.17.1")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 11, 2, 16, 50, 51, 0, time.UTC)
	if !rel.PublishedAt.Equal(want) || !rel.FromTag || len(rel.Assets) != 0 {
		t.Errorf("Release = %+v; se esperaba %v desde el tag, sin assets", rel, want)
	}

	tags, err := cb.Tags(ctx, "ziglang/zig")
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 || tags[0].Name != "0.17.1" || tags[1].Name != "0.17.0" || tags[1].Created.IsZero() {
		t.Errorf("Tags = %+v", tags)
	}

	if _, err := cb.Release(ctx, "ziglang/zig", "9.9.9"); err == nil {
		t.Error("un tag inexistente debería fallar")
	}
}

// TestCodebergFileURL: la URL del archivo del repo al tag, con escapes.
func TestCodebergFileURL(t *testing.T) {
	got := CodebergFileURL("ziglang/zig", "0.17.1", "doc/LICENSE 1")
	if want := "https://codeberg.org/ziglang/zig/raw/tag/0.17.1/doc/LICENSE%201"; got != want {
		t.Errorf("CodebergFileURL = %q; se esperaba %q", got, want)
	}
}
