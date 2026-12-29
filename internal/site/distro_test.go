package site

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpstreamVersion(t *testing.T) {
	for in, want := range map[string]string{
		"0.10.4-8+deb13u1": "0.10.4", "0.12.3+~0+20250330+~0.30.0-6": "0.12.3", "0.0.85+ruff0.16.10+ds-3": "0.0.85",
		"1:2.3-1": "2.3", "0.14.1~us1-0ubuntu4": "0.14.1", "4ubuntu2": "", "0.4.3-5+b2": "0.4.3",
		"1.0.0~rc2-1": "1.0.0~rc2", "18.24.2+ds-4": "18.24.2", "2.40a-1": "2.40a",
	} {
		if got := upstreamVersion(in); got != want {
			t.Errorf("upstreamVersion(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}

// TestUpdateDistro (specs/021, FR-007, FR-008): yq se compara con yq-go, no con
// el yq de Debian; una distribución que falla conserva sus datos y su fecha.
func TestUpdateDistro(t *testing.T) {
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		names := strings.Fields(q.Get("package"))
		if strings.Join(names, " ") != "lazygit yq-go zig" {
			t.Errorf("paquetes pedidos: %q", names)
		}
		switch {
		case r.URL.Path == "/debian" && q.Get("s") == "trixie,sid":
			w.Write([]byte(" lazygit | 0.50.0+ds1-1 | trixie | source\n lazygit | 0.50.0+ds1-1+b2 | trixie | amd64, arm64\n" +
				" lazygit | 0.60.0-1 | sid | riscv64\n yq | 3.4.3-2 | sid | all\n yq-go | 4.54.1+ds-2 | sid | amd64\n"))
		case r.URL.Path == "/ubuntu" && fail:
			http.Error(w, "caído", http.StatusBadGateway)
		case r.URL.Path == "/ubuntu" && strings.Contains(q.Get("s"), "noble-updates"):
			w.Write([]byte(" lazygit | 0.40.0-1 | noble/universe | amd64\n lazygit | 0.41.0-1 | noble-updates/universe | amd64\n zig | 4ubuntu2 | noble/universe | amd64\n"))
		default:
			t.Errorf("petición inesperada: %s", r.URL)
		}
	}))
	defer srv.Close()
	old := Madison
	Madison = map[string]string{"debian": srv.URL + "/debian?text=on", "ubuntu": srv.URL + "/ubuntu?text=on"}
	defer func() { Madison = old }()

	path := filepath.Join(t.TempDir(), "distro.json")
	d, err := ReadDistro(path)
	if err != nil {
		t.Fatal(err)
	}
	suites := []Suite{{Name: "trixie", Distro: "debian"}, {Name: "sid", Distro: "debian"}, {Name: "noble", Distro: "ubuntu"}}
	names := []string{"lazygit", "yq", "zig"}
	day := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if err := UpdateDistro(context.Background(), srv.Client(), d, suites, names, day); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		if got := d.Packages["lazygit"]; got["trixie"].Version != "0.50.0" || got["noble"].Version != "0.41.0" {
			t.Errorf("lazygit: %+v", got)
		}
		if _, ok := d.Packages["lazygit"]["sid"]; ok {
			t.Error("lazygit en sid solo existe para riscv64")
		}
		if got := d.Packages["yq"]["sid"]; got != (DistroVersion{"yq-go", "4.54.1"}) {
			t.Errorf("yq: %+v", got)
		}
		if got, ok := d.Packages["zig"]["noble"]; !ok || got.Version != "" {
			t.Errorf("zig: %+v", got)
		}
	}
	check()
	if err := WriteDistro(d, path); err != nil {
		t.Fatal(err)
	}
	if d, err = ReadDistro(path); err != nil {
		t.Fatal(err)
	}
	check()

	fail = true
	err = UpdateDistro(context.Background(), srv.Client(), d, suites, names, day.AddDate(0, 0, 7))
	if err == nil || !strings.Contains(err.Error(), "ubuntu") {
		t.Errorf("error = %v", err)
	}
	check()
	if d.Checked["debian"] != "2027-01-05" || d.Checked["ubuntu"] != "2026-12-29" {
		t.Errorf("fechas: %v", d.Checked)
	}

	m := &Model{Repo: Repo{Suites: suites}, Packages: []Package{{Name: "lazygit"}, {Name: "otro"}}}
	fillDistro(m, d)
	if m.Packages[0].Distro["trixie"].Version != "0.50.0" || m.Packages[1].Distro != nil || m.DistroChecked["debian"] == "" {
		t.Errorf("modelo: %+v", m)
	}
}
