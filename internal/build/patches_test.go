package build

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestApplyPatches: los parches de series se aplican en orden (con -pN),
// los comentarios se ignoran, sin series no pasa nada, y un parche que no
// aplica, una opción desconocida o una ruta fuera de debian/patches fallan.
func TestApplyPatches(t *testing.T) {
	ctx := context.Background()
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// setup arma un fuente y un debian/ con los parches dados; work queda
	// dentro de un repositorio git, como un clon de packages.
	setup := func(series string, patches map[string]string) (string, string) {
		root := t.TempDir()
		if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil { // un repositorio "de más arriba"
			t.Fatalf("git init: %v %s", err, out)
		}
		src, deb := filepath.Join(root, "work", "src"), filepath.Join(root, "debian")
		write(filepath.Join(src, ".cargo", "config.toml"), "[alias]\nx = \"run\"\n\n[target.x86_64-pc-windows-gnu]\nlinker = \"x86_64-w64-mingw32-gcc\"\n")
		write(filepath.Join(src, "README"), "uno\n")
		if series != "" {
			write(filepath.Join(deb, "patches", "series"), series)
		}
		for n, p := range patches {
			write(filepath.Join(deb, "patches", n), p)
		}
		return deb, src
	}
	dropLinker := "--- a/.cargo/config.toml\n+++ b/.cargo/config.toml\n@@ -1,5 +1,2 @@\n [alias]\n x = \"run\"\n-\n-[target.x86_64-pc-windows-gnu]\n-linker = \"x86_64-w64-mingw32-gcc\"\n"
	readme := "--- README\n+++ README\n@@ -1 +1 @@\n-uno\n+dos\n"

	deb, src := setup("# comentario\n\ndrop-linker.patch\nreadme.patch -p0 # sin prefijo\n",
		map[string]string{"drop-linker.patch": dropLinker, "readme.patch": readme})
	got, err := applyPatches(ctx, deb, src)
	if err != nil || strings.Join(got, ",") != "drop-linker.patch,readme.patch" {
		t.Fatalf("aplicar: %v %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(src, ".cargo", "config.toml")); string(b) != "[alias]\nx = \"run\"\n" {
		t.Errorf("config.toml: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "README")); string(b) != "dos\n" {
		t.Errorf("README: %q", b)
	}

	deb, src = setup("", nil)
	if got, err := applyPatches(ctx, deb, src); err != nil || got != nil {
		t.Errorf("sin series: %v %v", got, err)
	}

	for name, c := range map[string]struct{ series, patch, want string }{
		"no aplica":      {"x.patch\n", "--- a/README\n+++ b/README\n@@ -1 +1 @@\n-otro\n+dos\n", "debian/patches/x.patch no se aplica al fuente"},
		"opción":         {"x.patch -R\n", readme, `debian/patches/series:1: opción no admitida "-R"`},
		"ruta":           {"../x.patch\n", readme, "debian/patches/series:1: ruta inválida ../x.patch"},
		"sale del árbol": {"x.patch\n", "--- a/../fuera\n+++ b/../fuera\n@@ -0,0 +1 @@\n+x\n", "debian/patches/x.patch no se aplica al fuente"},
	} {
		deb, src := setup(c.series, map[string]string{"x.patch": c.patch})
		if _, err := applyPatches(ctx, deb, src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
