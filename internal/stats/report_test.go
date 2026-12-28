package stats

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"debfactory/internal/repo"
)

// history arma un historial de 20 días (del 1 al 20 de diciembre): fd baja 2
// al día en la primera mitad y 3 en la segunda; dive solo por navegador.
func history(t *testing.T) *Store {
	t.Helper()
	s := NewStore(t.TempDir())
	if err := s.SetStart(day("2026-12-01")); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		d := day("2026-12-01").AddDate(0, 0, i)
		n := 2
		if i >= 10 {
			n = 3
		}
		put(t, s, Day{Day: dayString(d), Status: Complete, Filtered: true, Downloads: []Row{
			{"fd", "1.0-0~tepache1", "amd64", n - 1, 0}, {"fd", "1.1-0~tepache1", "amd64", 1, 0}, {"dive", "0.1-0~tepache1+deb13", "amd64", 0, 1}}})
	}
	return s
}

func put(t *testing.T, s *Store, d Day) {
	t.Helper()
	if err := s.Write(d); err != nil {
		t.Fatal(err)
	}
}

var (
	reportNow = day("2026-12-21").Add(8 * time.Hour)
	published = &repo.State{Packages: map[string][]repo.Published{"fd": nil, "dive": nil, "uv": nil}}
)

func TestReport(t *testing.T) {
	s := history(t)
	r, err := s.Report(10, reportNow, published)
	if err != nil {
		t.Fatal(err)
	}
	if r.From != "2026-12-11" || r.To != "2026-12-20" || r.Days != 10 || r.Total != 30 || r.Other != 10 || r.Previous == nil || *r.Previous != 20 {
		t.Errorf("informe = %+v", r)
	}
	if len(r.Packages) != 2 || r.Packages[0].Package != "fd" || r.Packages[0].Apt != 30 || *r.Packages[0].Previous != 20 {
		t.Errorf("paquetes = %+v", r.Packages)
	}
	if !slices.Equal(r.Unused, []string{"dive", "uv"}) {
		t.Errorf("sin descargas = %v", r.Unused)
	}
	var b strings.Builder
	r.WriteText(&b)
	for _, want := range []string{"Con APT: 30 (periodo anterior: 20, +50 %)", "Publicados sin descargas con APT (2): dive uv", "no usuarios"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("falta %q en:\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "Aviso") {
		t.Errorf("avisos de más:\n%s", b.String())
	}
	js, _ := json.Marshal(r)
	if !strings.Contains(string(js), `"previous":20`) {
		t.Errorf("json = %s", js)
	}
}

func TestReportWithoutComparison(t *testing.T) {
	s := history(t)
	r, err := s.Report(15, reportNow, published)
	if err != nil || r.Previous != nil || r.Packages[0].Previous != nil || r.Days != 15 {
		t.Errorf("%+v %v", r, err)
	}
	// Más días que el historial: todo el que hay.
	if r, err = s.Report(90, reportNow, published); err != nil || r.From != "2026-12-01" || r.Days != 20 || r.Total != 50 {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := NewStore(t.TempDir()).Report(30, reportNow, published); !errors.Is(err, ErrNoHistory) {
		t.Errorf("sin historial: %v", err)
	}
}

func TestReportNotesAndPeaks(t *testing.T) {
	s := history(t)
	put(t, s, Day{Day: "2026-12-21", Status: NoData})
	put(t, s, Day{Day: "2026-12-22", Status: Complete, Estimated: true, Filtered: true, Downloads: []Row{{"fd", "1.1-0~tepache1", "amd64", 500, 0}}})
	put(t, s, Day{Day: "2026-12-24", Status: Complete, Downloads: []Row{{"fd", "1.1-0~tepache1", "amd64", 0, 9}}, Unknown: 4})
	r, err := s.Report(10, day("2026-12-25").Add(8*time.Hour), published)
	if err != nil {
		t.Fatal(err)
	}
	if r.Previous != nil {
		t.Error("comparó un periodo con huecos")
	}
	if len(r.Peaks) != 1 || r.Peaks[0] != (Peak{"2026-12-22", "fd", 500}) {
		t.Errorf("picos = %+v", r.Peaks)
	}
	var b strings.Builder
	r.WriteText(&b)
	for _, want := range []string{"1 día sin datos: 2026-12-21", "1 día sin recoger: 2026-12-23", "1 día con totales estimados: 2026-12-22",
		"1 día sin separar los clientes APT: 2026-12-24", "Desconocidas: 4", "Pico: 2026-12-22, 500 descargas de fd", "Sin comparación"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("falta %q en:\n%s", want, b.String())
		}
	}
}

func TestDetail(t *testing.T) {
	s := history(t)
	d, err := s.Detail("fd", 10, reportNow, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if d.Total != 30 || *d.Previous != 20 || len(d.Versions) != 2 || d.Versions[0].Version != "1.0-0~tepache1" || d.Versions[0].Apt != 20 ||
		!slices.Equal(d.Published, []string{"1.1-0~tepache1"}) {
		t.Errorf("detalle = %+v", d)
	}
	var b strings.Builder
	d.WriteText(&b)
	if !strings.Contains(b.String(), "Versiones publicadas en el periodo: 1 (1.1-0~tepache1)") {
		t.Errorf("texto:\n%s", b.String())
	}
}
