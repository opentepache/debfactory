package site

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "regenera testdata/site/*.json")

// TestExportFixture (specs/011, contracts/site-data.md): el modelo de
// testdata/project exportado es igual al fixture del contrato, que también usa
// opentepache-site. Con -update lo regenera.
func TestExportFixture(t *testing.T) {
	base := newFixture(t)
	l2 := newFixture(t)
	l2.addLevel2(t)
	for name, m := range map[string]*Model{"site.json": base.load(t), "level2.json": l2.load(t)} {
		path := filepath.Join(t.TempDir(), "site", "site.json")
		if err := Export(m, path); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fixture := filepath.Join("..", "..", "testdata", "site", name)
		if *update {
			if err := os.MkdirAll(filepath.Dir(fixture), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(fixture, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatalf("%v (regenera con go test ./internal/site/ -run TestExportFixture -update)", err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("el modelo exportado no coincide con testdata/site/%s; si el cambio es intencional, regenera con -update y copia el fixture a opentepache/site", name)
		}
	}
}

// TestExportAtomic: si el rename falla, no queda site.json ni temporales, y
// el archivo anterior sigue intacto.
func TestExportAtomic(t *testing.T) {
	m := newFixture(t).load(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "site.json")
	if err := os.WriteFile(path, []byte("anterior\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	renameFile = func(string, string) error { return errors.New("falla simulada") }
	defer func() { renameFile = os.Rename }()
	if err := Export(m, path); err == nil {
		t.Fatal("Export no devolvió el error del rename")
	}
	if got, _ := os.ReadFile(path); string(got) != "anterior\n" {
		t.Errorf("site.json cambió: %q", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("quedaron temporales: %v", entries)
	}
}
