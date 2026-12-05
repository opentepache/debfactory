package assemble

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/manifest"
)

func TestMan(t *testing.T) {
	dir := extracted(t, map[string]os.FileMode{
		"buf/share/man/man1/buf.1": 0o644, "buf/share/man/man1/buf-lint.1": 0o644, "doc/x.3pm": 0o644,
	})
	m := baseManifest()
	m.Man = []manifest.ManPage{{File: "buf/share/man/man1/*.1"}, {File: "doc/x.3pm"}}
	files, err := Man(m, "amd64", dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var dsts []string
	for _, f := range files {
		dsts = append(dsts, f.Dst)
		if f.Mode != 0o644 {
			t.Errorf("%s: modo %04o", f.Dst, f.Mode)
		}
	}
	want := []string{"/usr/share/man/man1/buf-lint.1.gz", "/usr/share/man/man1/buf.1.gz", "/usr/share/man/man3/x.3pm.gz"}
	if !slices.Equal(dsts, want) {
		t.Errorf("Man = %v", dsts)
	}
	gz, _ := os.ReadFile(files[1].Src)
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil || zr.Name != "" || !zr.ModTime.IsZero() {
		t.Errorf("gzip no es -9n: %v %q %v", err, zr.Name, zr.ModTime)
	}
	if text, _ := io.ReadAll(zr); string(text) != "buf/share/man/man1/buf.1" {
		t.Errorf("contenido = %q", text)
	}
	m.Man = []manifest.ManPage{{File: "nada/*.1"}}
	if _, err := Man(m, "amd64", dir, t.TempDir()); err == nil || !strings.Contains(err.Error(), `man[0]: el patrón "nada/*.1" no seleccionó ningún archivo`) {
		t.Errorf("error = %v", err)
	}
}

// TestManRenamed: {file, name} instala la página con otro nombre (fd.1 como
// fdfind.1), y la sección sale del nombre nuevo.
func TestManRenamed(t *testing.T) {
	dir := extracted(t, map[string]os.FileMode{"doc/fd.1": 0o644})
	m := baseManifest()
	m.Man = []manifest.ManPage{{File: "doc/fd.1", Name: "fdfind.1"}}
	files, err := Man(m, "amd64", dir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Dst != "/usr/share/man/man1/fdfind.1.gz" {
		t.Fatalf("Man = %v", files)
	}
	gz, _ := os.ReadFile(files[0].Src)
	zr, _ := gzip.NewReader(bytes.NewReader(gz))
	if text, _ := io.ReadAll(zr); string(text) != "doc/fd.1" {
		t.Errorf("contenido = %q", text)
	}
}

// TestCompletionsCommand: completions.command da nombre a los archivos (bash
// y fish los cargan por el nombre del comando, no del paquete).
func TestCompletionsCommand(t *testing.T) {
	dir := extracted(t, map[string]os.FileMode{"complete/rg.bash": 0o644, "complete/_rg": 0o644})
	m := baseManifest()
	m.Completions = manifest.Completions{
		Command: "rg",
		Bash:    &manifest.Completion{File: "complete/rg.bash"},
		Zsh:     &manifest.Completion{File: "complete/_rg"},
		Fish:    &manifest.Completion{Generate: "rg --generate complete-fish"},
	}
	gen := func(context.Context, string, string, []string) ([]byte, error) {
		return []byte("complete -c rg\n"), nil
	}
	files, err := Completions(context.Background(), m, "amd64", dir, t.TempDir(), nil, gen)
	if err != nil {
		t.Fatal(err)
	}
	var dsts []string
	for _, f := range files {
		dsts = append(dsts, f.Dst)
	}
	want := []string{"/usr/share/bash-completion/completions/rg", "/usr/share/zsh/vendor-completions/_rg",
		"/usr/share/fish/vendor_completions.d/rg.fish"}
	if !slices.Equal(dsts, want) {
		t.Errorf("Completions = %v", dsts)
	}
}

func TestCompletions(t *testing.T) {
	dir := extracted(t, map[string]os.FileMode{"buf/etc/bash_completion.d/buf": 0o644, "tool": 0o755})
	m := baseManifest()
	m.Completions = manifest.Completions{
		Bash: &manifest.Completion{File: "buf/etc/bash_completion.d/buf"},
		Fish: &manifest.Completion{Generate: "tool completion fish"},
	}
	installed := []File{{Dst: "/usr/bin/tool", Src: filepath.Join(dir, "tool"), Mode: 0o755}}
	var gotArgv []string
	var staged bool
	gen := func(_ context.Context, arch, stage string, argv []string) ([]byte, error) {
		gotArgv = argv
		_, err := os.Stat(filepath.Join(stage, "usr/bin/tool"))
		staged = err == nil && arch == "arm64"
		return []byte("complete -c tool\n"), nil
	}
	files, err := Completions(context.Background(), m, "arm64", dir, t.TempDir(), installed, gen)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Dst != "/usr/share/bash-completion/completions/tool" ||
		files[1].Dst != "/usr/share/fish/vendor_completions.d/tool.fish" {
		t.Fatalf("Completions = %v", files)
	}
	if !slices.Equal(gotArgv, []string{"tool", "completion", "fish"}) || !staged {
		t.Errorf("argv = %v, árbol preparado = %v", gotArgv, staged)
	}
	m.Completions = manifest.Completions{Zsh: &manifest.Completion{File: "no/existe"}}
	if _, err := Completions(context.Background(), m, "amd64", dir, t.TempDir(), installed, gen); err == nil ||
		!strings.Contains(err.Error(), `completions.zsh.file: no existe "no/existe"`) {
		t.Errorf("error = %v", err)
	}
}
