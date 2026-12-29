package site

import (
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestContents (specs/021, FR-006): órdenes, autocompletado, manual, tamaños
// y dependencias salen de los índices de la generación, de la versión actual.
func TestContents(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "dists", "trixie", "main")
	if err := os.MkdirAll(filepath.Join(base, "binary-amd64"), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(base, "Contents-amd64.gz"))
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	z.Write([]byte("FILE LOCATION\nusr/bin/fdfind utils/fd-find\nusr/share/bash-completion/completions/fdfind utils/fd-find\n" +
		"usr/share/zsh/vendor-completions/_fdfind utils/fd-find\nusr/share/man/man1/fdfind.1.gz utils/fd-find\n" +
		"usr/bin/fdfind utils/fd-find\nusr/share/man/man1/fdfind.1.gz utils/fd-find\n" + // otra versión
		"usr/share/doc/a b/con espacios utils/otro,utils/fd-find\nusr/bin/otro utils/otro\n"))
	z.Close()
	f.Close()
	pk := "Package: fd-find\nVersion: 1.0-0~tepache1\nSize: 9\nInstalled-Size: 9\n\n" +
		"Package: fd-find\nVersion: 2.0-0~tepache1\nDepends: libc6 (>= 2.36), a (= 1) | b, libc6 (<< 3)\nSize: 1234\nInstalled-Size: 56\nDescription: x\n texto: no es un campo\n"
	if err := os.WriteFile(filepath.Join(base, "binary-amd64", "Packages"), []byte(pk), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Model{Repo: Repo{Component: "main"}, Packages: []Package{
		{Name: "fd-find", Versions: []Version{{Version: "2.0-0~tepache1", Suites: []string{"trixie"}, Architectures: []string{"amd64"}}}},
		{Name: "falta", Versions: []Version{{Version: "1", Suites: []string{"trixie"}, Architectures: []string{"amd64"}}}},
		{Name: "sin-indice", Versions: []Version{{Version: "1", Suites: []string{"sid"}, Architectures: []string{"amd64"}}}},
	}}
	var warns []string
	fillContents(m, dir, func(s string) { warns = append(warns, s) })
	want := &Contents{Arch: "amd64", Commands: []string{"fdfind"}, Completions: []string{"bash", "zsh"}, ManPages: 1,
		Depends: []string{"libc6", "a | b"}, Download: 1234, Installed: 56}
	if got := m.Packages[0].Contents; !reflect.DeepEqual(got, want) {
		t.Errorf("contenido = %+v, se esperaba %+v", got, want)
	}
	if m.Packages[1].Contents != nil || m.Packages[2].Contents != nil {
		t.Error("un paquete sin datos no debe tener contenido")
	}
	if !strings.Contains(strings.Join(warns, "\n"), "Contents-amd64.gz") {
		t.Errorf("sin aviso por el índice que falta: %q", warns)
	}
}
