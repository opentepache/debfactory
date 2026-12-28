package ci

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"debfactory/internal/config"
	"debfactory/internal/repo"
	"debfactory/internal/stats"
)

// TestCheckStats: el atraso de la recogida abre un issue sin cifras, que se
// cierra al ponerse al día; un historial dañado no hace fallar nada (FR-007).
func TestCheckStats(t *testing.T) {
	ctx := context.Background()
	n, gh, out := newNotifier(t)
	now := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	data := t.TempDir()
	x := &run{Runner: &Runner{Cfg: &config.Config{}, Out: n.Out, Repo: &repo.Env{DataDir: data, Now: func() time.Time { return now }}}, notify: n}

	x.checkStats(ctx) // sin activar
	st := stats.NewStore(data)
	if err := st.SetStart(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	write := func(day string) {
		if err := st.Write(stats.Day{Day: day, Status: stats.Complete, Filtered: true,
			Downloads: []stats.Row{{Package: "fd", Version: "1", Arch: "amd64", Apt: 98765}}}); err != nil {
			t.Fatal(err)
		}
	}
	write("2026-12-16")
	x.checkStats(ctx) // el 17 terminó hace 2 días y 8 horas
	if is := gh.OpenIssues(); len(is) != 0 {
		t.Fatalf("aviso antes de tiempo: %+v", is)
	}
	now = now.AddDate(0, 0, 1)
	x.checkStats(ctx)
	is := gh.OpenIssues()
	if len(is) != 1 || !strings.Contains(is[0].Body, "faltan 4 días desde el 2026-12-17") || strings.Contains(is[0].Body, "98765") {
		t.Fatalf("issues = %+v", is)
	}
	for _, d := range []string{"2026-12-17", "2026-12-18", "2026-12-19", "2026-12-20"} {
		write(d)
	}
	x.checkStats(ctx)
	if is := gh.OpenIssues(); len(is) != 0 {
		t.Errorf("no se cerró al ponerse al día: %+v", is)
	}
	if err := os.WriteFile(filepath.Join(data, "stats", "meta.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	x.checkStats(ctx)
	if len(gh.OpenIssues()) != 0 || len(x.errs) != 0 || !strings.Contains(out.String(), "estadísticas de descargas") {
		t.Errorf("historial dañado: %+v %q", x.errs, out.String())
	}
}

func TestStatsChecks(t *testing.T) {
	now := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	r := &Runner{Cfg: &config.Config{}, Repo: &repo.Env{DataDir: t.TempDir(), Now: func() time.Time { return now }}}
	enabled := errors.New("disabled")
	show := "Result=exit-code\nExecMainStatus=1\nExecMainStartTimestamp=x\n"
	h := Host{Run: func(string, ...string) error { return enabled },
		Output: func(string, ...string) ([]byte, error) { return []byte(show), nil }}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if cs := r.statsChecks(h, path); len(cs) != 0 {
		t.Errorf("sin configurar: %+v", cs)
	}
	conf := "schema: 1\nprovider: cloudflare\nzone: 0123456789abcdef0123456789abcdef\nhost: apt.example.org\n"
	os.WriteFile(path, []byte(conf), 0o644)
	if err := stats.NewStore(r.Repo.DataDir).SetStart(now.AddDate(0, 0, -5)); err != nil {
		t.Fatal(err)
	}
	warn := 0
	for _, c := range r.statsChecks(h, path) {
		if !c.OK && !c.Warn {
			t.Errorf("es un fallo y debía ser un aviso: %+v", c)
		}
		if c.Warn {
			warn++
		}
	}
	if warn != 4 { // copia, temporizador, último disparo y días
		t.Errorf("avisos = %d", warn)
	}
	os.WriteFile(path, []byte(conf+"x: 1\n"), 0o644)
	if cs := r.statsChecks(h, path); len(cs) != 1 || !cs[0].Warn {
		t.Errorf("configuración dañada: %+v", cs)
	}
}
