package stats

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := parseDay(s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestStore(t *testing.T) {
	s := NewStore(t.TempDir())
	if _, ok, err := s.Start(); ok || err != nil {
		t.Fatalf("vacío: %v %v", ok, err)
	}
	if _, ok, err := s.Read(day("2026-12-01")); ok || err != nil {
		t.Fatalf("día ausente: %v %v", ok, err)
	}
	d := Day{Day: "2026-12-01", Status: Complete, Filtered: true, Downloads: []Row{
		{"uv", "1", "amd64", 1, 0}, {"fd", "2", "arm64", 0, 0}, {"fd", "1", "arm64", 0, 3}, {"fd", "1", "amd64", 2, 0}}}
	if err := s.Write(d); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Read(day("2026-12-01"))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if len(got.Downloads) != 3 || got.Downloads[0].Arch != "amd64" || got.Downloads[2].Package != "uv" {
		t.Errorf("filas sin ordenar o en cero: %+v", got.Downloads)
	}
	if err := s.Write(d); err == nil || !strings.Contains(err.Error(), "ya está recogido") {
		t.Errorf("un día guardado es final: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "days"))
	if len(entries) != 1 {
		t.Errorf("quedaron temporales: %v", entries)
	}
}

func TestStoreDamaged(t *testing.T) {
	s := NewStore(t.TempDir())
	path := filepath.Join(s.Dir, "days", "2026-12-01.json")
	for _, text := range []string{"{", `{"schema":2,"day":"2026-12-01","status":"complete"}`,
		`{"schema":1,"day":"2026-12-02","status":"complete"}`, `{"schema":1,"day":"2026-12-01","status":"x"}`} {
		writeFile(t, path, text)
		if _, _, err := s.Read(day("2026-12-01")); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: %v", text, err)
		}
	}
	writeFile(t, filepath.Join(s.Dir, "meta.json"), "{")
	if _, _, err := s.Start(); err == nil {
		t.Error("meta.json dañado")
	}
}

func TestStoreLock(t *testing.T) {
	s := NewStore(t.TempDir())
	release, err := s.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Lock(); err == nil {
		t.Error("dos recogidas a la vez")
	}
	release()
	if release, err = s.Lock(); err != nil {
		t.Fatal(err)
	}
	release()
}
