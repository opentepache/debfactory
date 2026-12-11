package gomod

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

const fx = "../../testdata/gomod"

func TestGoVersion(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(fx, "src/go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := GoVersion(data); err != nil || v != "1.27.0" {
		t.Fatalf("GoVersion = %q, %v", v, err)
	}
	if v, err := GoVersion([]byte("module x\n")); err != nil || v != "1.16" {
		t.Fatalf("sin línea go = %q, %v", v, err)
	}
	if _, err := GoVersion([]byte("module x\ngo uno\n")); err == nil {
		t.Fatal("versión inválida aceptada")
	}
}

func TestCompareGo(t *testing.T) {
	order := []string{"1.20", "1.21.3", "1.27", "1.27rc1", "1.27rc2", "1.27.0", "1.27.1", "1.27.10", "1.28"}
	for i := range order {
		for j := range order {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := CompareGo(order[i], order[j]); got != want {
				t.Errorf("CompareGo(%s, %s) = %d, quiero %d", order[i], order[j], got, want)
			}
		}
	}
	if CompareGo("1.27beta1", "1.27rc1") != -1 {
		t.Error("beta debe ir antes que rc")
	}
}

func TestParseSum(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join(fx, "src/go.sum"))
	s, err := ParseSum(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(s) != 3 {
		t.Fatalf("entradas = %d, quiero 3 (sin las líneas /go.mod): %v", len(s), s)
	}
	if s.Hash("example.com/a", "v1.0.0") != "h1:G0apv+yTT0tofFHVnJvq4xebXWC2VEj30o/JPcRcYVU=" {
		t.Error("hash de example.com/a")
	}
	if s.Hash("example.com/unused", "v1.0.0") != "" {
		t.Error("una línea /go.mod no es el hash del módulo")
	}
	if _, err := ParseSum([]byte("x v1\n")); err == nil {
		t.Error("línea inválida aceptada")
	}
}

func TestParseModulesTxt(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join(fx, "vendor/modules.txt"))
	mods, err := ParseModulesTxt(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Module{
		{Path: "example.com/Upper", Version: "v0.1.0"},
		{Path: "example.com/a", Version: "v1.0.0"},
		{Path: "example.com/local", Version: "v0.0.0-00010101000000-000000000000", Replace: "./local"},
		{Path: "example.com/old", Version: "v1.0.0", Replace: "example.com/new", ReplaceVersion: "v1.1.0"},
	}
	if len(mods) != len(want) {
		t.Fatalf("módulos = %+v", mods)
	}
	for i := range want {
		if mods[i] != want[i] {
			t.Errorf("módulo %d = %+v, quiero %+v", i, mods[i], want[i])
		}
	}
	if !mods[2].Local() || mods[3].Local() || mods[0].Local() {
		t.Error("Local")
	}
	if p, v := mods[3].Source(); p != "example.com/new" || v != "v1.1.0" {
		t.Errorf("Source del reemplazo = %s %s", p, v)
	}
	if _, err := ParseModulesTxt([]byte("example.com/a\n")); err == nil {
		t.Error("paquete sin módulo aceptado")
	}
}

func TestEscapePath(t *testing.T) {
	if got := EscapePath("example.com/Upper/BIG"); got != "example.com/!upper/!b!i!g" {
		t.Fatal(got)
	}
}

func TestHashZip(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join(fx, "src/go.sum"))
	sum, _ := ParseSum(data)
	for _, m := range [][3]string{
		{"example.com/a", "v1.0.0", "example.com/a"},
		{"example.com/Upper", "v0.1.0", "example.com/!upper"},
		{"example.com/new", "v1.1.0", "example.com/new"},
	} {
		got, err := HashZip(filepath.Join(fx, "cache/download", m[2], "@v", m[1]+".zip"))
		if err != nil {
			t.Fatal(err)
		}
		if want := sum.Hash(m[0], m[1]); got != want {
			t.Errorf("%s: HashZip = %s, go.sum = %s", m[0], got, want)
		}
	}
	// Un byte distinto cambia el hash.
	p := filepath.Join(t.TempDir(), "m.zip")
	f, _ := os.Create(p)
	z := zip.NewWriter(f)
	w, _ := z.Create("example.com/a@v1.0.0/LICENSE")
	w.Write([]byte("otra\n"))
	z.Close()
	f.Close()
	got, err := HashZip(p)
	if err != nil || got == sum.Hash("example.com/a", "v1.0.0") {
		t.Fatalf("HashZip con otro contenido = %s, %v", got, err)
	}
}
