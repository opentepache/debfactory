package stats

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type hit struct {
	at   time.Time
	path string
	apt  bool
}

// fakeSource cuenta como el hosting: por intervalo semiabierto.
type fakeSource struct {
	lim   Limits
	hits  []hit
	fail  map[string]bool // días que fallan
	calls int
	// aptExtra simula el muestreo: la consulta con filtro da de más.
	aptExtra int
}

func (f *fakeSource) Limits(context.Context) (Limits, error) { return f.lim, nil }

func (f *fakeSource) Paths(_ context.Context, from, to time.Time, onlyAPT bool) (Counts, error) {
	f.calls++
	if f.fail[dayString(from)] {
		return Counts{}, errors.New("HTTP 502")
	}
	if to.Sub(from) > f.lim.MaxDuration {
		return Counts{}, errors.New("intervalo demasiado largo")
	}
	c := Counts{ByPath: map[string]int{}}
	for _, h := range f.hits {
		if !h.at.Before(from) && h.at.Before(to) && (h.apt || !onlyAPT) {
			c.ByPath[h.path]++
		}
	}
	if onlyAPT && f.aptExtra > 0 {
		c.Estimated = true
		for p := range c.ByPath {
			c.ByPath[p] += f.aptExtra
		}
	}
	c.Truncated = len(c.ByPath) >= f.lim.MaxRows
	return c, nil
}

func (f *fakeSource) add(n int, at time.Time, path string, apt bool) {
	for i := range n {
		f.hits = append(f.hits, hit{at.Add(time.Duration(i) * time.Minute), path, apt})
	}
}

func newCollector(t *testing.T, now time.Time) (*Collector, *fakeSource, *[]string) {
	t.Helper()
	src := &fakeSource{lim: Limits{Retention: 5 * 24 * time.Hour, MaxDuration: 24 * time.Hour, MaxRows: 100, CanFilter: true}, fail: map[string]bool{}}
	var log []string
	return &Collector{Source: src, Store: NewStore(t.TempDir()), Index: testIndex(t), Now: now,
		Log: func(s string) { log = append(log, s) }}, src, &log
}

func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(p)
			b.WriteString(p + "\n" + string(data))
		}
		return err
	})
	return b.String()
}

func readDay(t *testing.T, s *Store, name string) Day {
	t.Helper()
	d, ok, err := s.Read(day(name))
	if err != nil || !ok {
		t.Fatalf("%s: %v %v", name, ok, err)
	}
	return d
}

func TestCollect(t *testing.T) {
	now := day("2026-12-20").Add(8 * time.Hour)
	c, src, log := newCollector(t, now)
	d19 := day("2026-12-19")
	src.add(12, d19.Add(time.Hour), poolURL("fd", "5"), true)
	src.add(3, d19.Add(time.Hour), poolURL("fd", "5"), false)
	src.add(2, d19, poolURL("fd", "f"), true) // desconocido
	src.add(1, day("2026-12-20"), poolURL("fd", "5"), true)

	res, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Retención de 5 días a las 08:00 del 20: el primer día entero es el 16.
	if res != (Result{Collected: 4}) {
		t.Errorf("resultado = %+v", res)
	}
	d := readDay(t, c.Store, "2026-12-19")
	if len(d.Downloads) != 1 || d.Downloads[0] != (Row{"fd", "1.1-0~tepache1", "amd64", 12, 3}) || d.Unknown != 2 || !d.Filtered || d.Estimated {
		t.Errorf("día = %+v", d)
	}
	if has, _ := c.Store.Has(day("2026-12-20")); has {
		t.Error("se guardó el día en curso")
	}
	if got := (*log)[3]; got != "stats: 2026-12-19: 12 descargas con APT, 3 de otros, 2 desconocidas" {
		t.Errorf("log = %q", got)
	}
	// Repetir no cambia nada ni vuelve a consultar.
	before, calls := snapshot(t, c.Store.Dir), src.calls
	for range 10 {
		if res, err := c.Collect(context.Background()); err != nil || res != (Result{}) {
			t.Fatal(res, err)
		}
	}
	if snapshot(t, c.Store.Dir) != before || src.calls != calls {
		t.Error("repetir cambió el historial o consultó de nuevo")
	}
}

func TestCollectSettle(t *testing.T) {
	c, _, _ := newCollector(t, day("2026-12-20").Add(5*time.Hour))
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if has, _ := c.Store.Has(day("2026-12-19")); has {
		t.Error("se guardó un día terminado hace menos de 6 horas")
	}
	readDay(t, c.Store, "2026-12-18")
}

func TestCollectAfterPause(t *testing.T) {
	c, src, _ := newCollector(t, day("2026-12-10").Add(8*time.Hour))
	ctx := context.Background()
	if _, err := c.Collect(ctx); err != nil {
		t.Fatal(err)
	}
	// 4 días de pausa, dentro de la retención: se recuperan enteros.
	src.add(7, day("2026-12-11").Add(time.Hour), poolURL("dive", "3"), true)
	c.Now = day("2026-12-14").Add(8 * time.Hour)
	if res, err := c.Collect(ctx); err != nil || res != (Result{Collected: 4}) {
		t.Fatalf("pausa corta: %+v %v", res, err)
	}
	if apt, _ := readDay(t, c.Store, "2026-12-11").Totals(); apt != 7 {
		t.Errorf("2026-12-11: %d", apt)
	}
	// 10 días de pausa: los que el hosting ya no tiene quedan sin datos.
	c.Now = day("2026-12-24").Add(8 * time.Hour)
	if res, err := c.Collect(ctx); err != nil || res != (Result{Collected: 4, NoData: 6}) {
		t.Fatalf("pausa larga: %+v %v", res, err)
	}
	if d := readDay(t, c.Store, "2026-12-14"); d.Status != NoData {
		t.Errorf("día perdido: %+v", d)
	}
}

func TestCollectFailedDay(t *testing.T) {
	c, src, _ := newCollector(t, day("2026-12-20").Add(8*time.Hour))
	src.fail["2026-12-17"] = true
	res, err := c.Collect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "2026-12-17") || res != (Result{Collected: 3, Pending: 1}) {
		t.Fatalf("%+v %v", res, err)
	}
	if since, n, err := c.Store.Behind(c.Now); err != nil || n != 1 || dayString(since) != "2026-12-17" {
		t.Errorf("atraso: %v %d %v", since, n, err)
	}
	delete(src.fail, "2026-12-17")
	if res, err := c.Collect(context.Background()); err != nil || res != (Result{Collected: 1}) {
		t.Fatalf("segunda corrida: %+v %v", res, err)
	}
}

func TestCollectSplits(t *testing.T) {
	c, src, _ := newCollector(t, day("2026-12-20").Add(8*time.Hour))
	src.lim.MaxRows = 3
	d := day("2026-12-19")
	src.add(2, d.Add(1*time.Hour), poolURL("fd", "1"), true)
	src.add(2, d.Add(7*time.Hour), poolURL("fd", "5"), true)
	src.add(2, d.Add(13*time.Hour), poolURL("dive", "3"), true)
	src.add(2, d.Add(19*time.Hour), poolURL("dive", "4"), true)
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if apt, _ := readDay(t, c.Store, "2026-12-19").Totals(); apt != 8 {
		t.Errorf("partido: %d descargas; se esperaban 8", apt)
	}
	// Un intervalo mínimo que sigue truncado es un fallo, no un total parcial.
	c, src, _ = newCollector(t, day("2026-12-20").Add(8*time.Hour))
	src.lim.MaxRows = 1
	src.add(1, d, poolURL("fd", "1"), true)
	if _, err := c.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "incompleta") {
		t.Errorf("truncado sin remedio: %v", err)
	}
	if has, _ := c.Store.Has(d); has {
		t.Error("se guardó un día incompleto")
	}
}

func TestCollectUnfilteredAndSampled(t *testing.T) {
	c, src, log := newCollector(t, day("2026-12-20").Add(8*time.Hour))
	src.lim.CanFilter = false
	src.add(4, day("2026-12-19"), poolURL("fd", "5"), true)
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := readDay(t, c.Store, "2026-12-19")
	if apt, other := d.Totals(); d.Filtered || apt != 0 || other != 4 || !strings.Contains((*log)[3], "sin filtrar") {
		t.Errorf("sin filtro: %+v %q", d, (*log)[3])
	}
	c, src, log = newCollector(t, day("2026-12-20").Add(8*time.Hour))
	src.aptExtra = 5
	src.add(4, day("2026-12-19"), poolURL("fd", "5"), true)
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	d = readDay(t, c.Store, "2026-12-19")
	if apt, other := d.Totals(); !d.Estimated || apt != 9 || other != 0 || !strings.HasSuffix((*log)[3], "(estimado)") {
		t.Errorf("muestreo: %+v %q", d, (*log)[3])
	}
}

// Un día guardado antes de reconocer los nombres de nivel 2 se corrige una vez.
func TestCollectFix(t *testing.T) {
	const l2 = "/pool/main/d/dive/dive_0.1-0%7etepache1%2bdeb13_amd64.deb"
	ctx := context.Background()
	c, src, log := newCollector(t, day("2026-12-20").Add(8*time.Hour))
	old := []Row{{"fd", "1.1-0~tepache1", "amd64", 12, 3}}
	if err := c.Store.SetStart(day("2026-12-14")); err != nil {
		t.Fatal(err)
	}
	for _, d := range []Day{
		{Day: "2026-12-14", Status: Complete, Filtered: true, Unknown: 5}, // el hosting ya no lo tiene
		{Day: "2026-12-15", Status: NoData},
		{Day: "2026-12-16", Status: Complete, Filtered: true, Downloads: old}, // sin desconocidas
		{Day: "2026-12-17", Status: Complete, Filtered: true, Downloads: old, Unknown: 8},
		{Day: "2026-12-18", Status: Complete, Filtered: true, Downloads: old, Unknown: 4},
	} {
		if err := c.Store.Write(d); err != nil {
			t.Fatal(err)
		}
	}
	d17, original := day("2026-12-17"), c.Store.dayPath("2026-12-17")
	before, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	src.add(6, d17, l2, true)
	src.add(1, d17, l2, false)
	src.add(1, d17, poolURL("fd", "f"), true)
	src.add(9, d17, poolURL("fd", "5"), true) // con muestreo, otra cifra que la guardada
	src.fail["2026-12-18"] = true

	res, err := c.Collect(ctx)
	if err == nil || !strings.Contains(err.Error(), "2026-12-18: corrección") || res != (Result{Collected: 1, Fixed: 1}) {
		t.Fatalf("%+v %v", res, err)
	}
	d := readDay(t, c.Store, "2026-12-17")
	want := []Row{{"dive", "0.1-0~tepache1+deb13", "amd64", 6, 1}, old[0]}
	if !slices.Equal(d.Downloads, want) || d.Unknown != 1 || d.Attribution != Attribution {
		t.Errorf("día corregido = %+v", d)
	}
	if after, _ := os.ReadFile(original); string(after) != string(before) {
		t.Error("cambió el archivo original del día")
	}
	if got := (*log)[0]; got != "stats: 2026-12-17: corregido: 6 descargas con APT y 1 de otros eran desconocidas; quedan 1" {
		t.Errorf("log = %q", got)
	}
	if d := readDay(t, c.Store, "2026-12-14"); d.Unknown != 5 || d.Attribution != 0 {
		t.Errorf("día fuera de la retención: %+v", d)
	}
	// El que falló se corrige en la siguiente; después no se repite nada.
	delete(src.fail, "2026-12-18")
	if res, err := c.Collect(ctx); err != nil || res != (Result{Fixed: 1}) {
		t.Fatalf("segunda corrida: %+v %v", res, err)
	}
	snap, calls := snapshot(t, c.Store.Dir), src.calls
	if res, err := c.Collect(ctx); err != nil || res != (Result{}) || src.calls != calls || snapshot(t, c.Store.Dir) != snap {
		t.Errorf("repetir: %+v %v", res, err)
	}
}
