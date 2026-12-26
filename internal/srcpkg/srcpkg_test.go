package srcpkg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"debfactory/internal/installtest"
)

func input(t *testing.T) Input {
	t.Helper()
	return Input{
		Name: "tepache-hello", Upstream: "1.0.0", Version: "1.0.0-0~tepache1+deb12", Suite: "bookworm",
		Maintainer: "Juan Pavon <pavon.gnu@gmail.com>", Epoch: 1767225600,
		Orig:      "../../testdata/fixtures/level2/tepache-hello-1.0.0.tar.gz",
		OrigName:  "tepache-hello_1.0.0.orig.tar.gz",
		DebianDir: "../../testdata/fixtures/level2/tepache-hello/debian",
	}
}

// TestChangelog: el formato exacto de research D6.
func TestChangelog(t *testing.T) {
	want := "tepache-hello (1.0.0-0~tepache1+deb12) bookworm; urgency=medium\n\n" +
		"  * OpenTepache build of 1.0.0 for bookworm.\n\n" +
		" -- Juan Pavon <pavon.gnu@gmail.com>  Thu, 01 Jan 2026 00:00:00 +0000\n"
	if got := string(Changelog(input(t))); got != want {
		t.Errorf("changelog =\n%s\nwant\n%s", got, want)
	}
}

// TestPrepare: el .orig es el tarball byte a byte y debian/ lleva el
// changelog de la suite; rules conserva el bit de ejecución.
func TestPrepare(t *testing.T) {
	in := input(t)
	dir := t.TempDir()
	if err := Prepare(in, dir); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(in.Orig)
	b, err := os.ReadFile(filepath.Join(dir, in.OrigName))
	if err != nil || string(a) != string(b) {
		t.Fatalf("el .orig no es el tarball de upstream: %v", err)
	}
	cl, _ := os.ReadFile(filepath.Join(dir, "debian/changelog"))
	if !strings.HasPrefix(string(cl), "tepache-hello (1.0.0-0~tepache1+deb12) bookworm;") {
		t.Errorf("changelog = %s", cl)
	}
	st, err := os.Stat(filepath.Join(dir, "debian/rules"))
	if err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("rules sin bit de ejecución: %v", err)
	}
	if f, _ := os.ReadFile(filepath.Join(dir, "debian/source/format")); strings.TrimSpace(string(f)) != "3.0 (quilt)" {
		t.Errorf("format = %q", f)
	}
	if in.TreeDir() != "tepache-hello-1.0.0" {
		t.Errorf("TreeDir = %s", in.TreeDir())
	}
}

// TestPrepareRejectsFormat: el nivel 2 usa 3.0 (quilt).
func TestPrepareRejectsFormat(t *testing.T) {
	in := input(t)
	src := t.TempDir()
	if err := os.CopyFS(src, os.DirFS(in.DebianDir)); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(src, "source/format"), []byte("3.0 (native)\n"), 0o644)
	in.DebianDir = src
	if err := Prepare(in, t.TempDir()); err == nil || !strings.Contains(err.Error(), "3.0 (quilt)") {
		t.Fatalf("error = %v", err)
	}
}

// TestVersionOrder: el orden de las versiones con sufijo (constitución VI).
func TestVersionOrder(t *testing.T) {
	cases := []struct{ a, op, b string }{
		{"1.2.3-0~tepache1+deb12", "lt", "1.2.3-1"}, // cede ante Debian
		{"1.2.3-0~tepache1+deb12", "lt", "1.2.3-0~tepache1+deb13"},
		{"1.2.3-0~tepache2+deb12", "gt", "1.2.3-0~tepache1+deb13"},
		{"1.2.3-0~tepache1+u2404", "lt", "1.2.3-0~tepache1+u2604"},
		{"1.2.3-0~tepache1+deb13", "gt", "1.2.3-0~tepache1"},
		{"1.2.4-0~tepache1+deb12", "gt", "1.2.3-0~tepache9+debsid"},
	}
	for _, c := range cases {
		ok, err := installtest.CompareVersions(c.a, c.op, c.b)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			t.Errorf("se esperaba %s %s %s", c.a, c.op, c.b)
		}
	}
}

// TestBuildComponentStable (research D3): el componente zigdeps es el mismo
// archivo en dos ejecuciones y lleva el directorio del componente.
func TestBuildComponentStable(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "uucode-0.2.0-ZZjB"), 0o755)
	os.WriteFile(filepath.Join(dir, "uucode-0.2.0-ZZjB", "build.zig"), []byte("x"), 0o644)
	mtime := time.Unix(1767225600, 0).UTC()
	a, b := filepath.Join(t.TempDir(), "a.tar.xz"), filepath.Join(t.TempDir(), "b.tar.xz")
	for _, p := range []string{a, b} {
		if err := BuildComponent(context.Background(), dir, "zigdeps", mtime, p); err != nil {
			t.Fatal(err)
		}
	}
	da, _ := os.ReadFile(a)
	db, _ := os.ReadFile(b)
	if len(da) == 0 || string(da) != string(db) {
		t.Fatal("el componente no es determinista")
	}
	out, err := exec.Command("tar", "-tJf", a).Output()
	if err != nil || !strings.Contains(string(out), "zigdeps/uucode-0.2.0-ZZjB/build.zig") {
		t.Errorf("contenido: %v\n%s", err, out)
	}
	if ComponentName("ghostty", "1.4.0", "zigdeps") != "ghostty_1.4.0.orig-zigdeps.tar.xz" {
		t.Error("nombre del componente")
	}
}

// TestPrepareComponents: Prepare copia los componentes y escribe
// debian/upstream/toolchain.
func TestPrepareComponents(t *testing.T) {
	in := input(t)
	comp := filepath.Join(t.TempDir(), "z.tar.xz")
	os.WriteFile(comp, []byte("tar"), 0o644)
	in.Components = map[string]string{"zigdeps": comp}
	in.Toolchain = "name: zig\n"
	dir := t.TempDir()
	if err := Prepare(in, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tepache-hello_1.0.0.orig-zigdeps.tar.xz")); err != nil {
		t.Error(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "debian/upstream/toolchain")); string(b) != "name: zig\n" {
		t.Errorf("toolchain = %q", b)
	}
}

// TestPrepareToolchainKey (specs/013): la llave GPG del toolchain va a
// debian/upstream/toolchain-key.asc; sin llave no se escribe.
func TestPrepareToolchainKey(t *testing.T) {
	in := input(t)
	in.Toolchain = "name: go\n"
	key := filepath.Join(t.TempDir(), "k.asc")
	os.WriteFile(key, []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\n"), 0o644)
	in.ToolchainKey = key
	dir := t.TempDir()
	if err := Prepare(in, dir); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ToolchainKeyPath)); err != nil || !strings.HasPrefix(string(b), "-----BEGIN PGP") {
		t.Errorf("llave: %v %q", err, b)
	}
	in.ToolchainKey = ""
	dir = t.TempDir()
	if err := Prepare(in, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ToolchainKeyPath)); err == nil {
		t.Error("llave escrita sin ToolchainKey")
	}
}

// TestPrepareUpstreamFiles (specs/014): cargo.mk y cargo-config.toml van a
// debian/upstream/; un nombre con ruta se rechaza.
func TestPrepareUpstreamFiles(t *testing.T) {
	in := input(t)
	in.UpstreamFiles = map[string][]byte{"cargo.mk": []byte("CARGO_BUILD_MAIN :=\n"), "cargo-config.toml": []byte("[source.crates-io]\n")}
	dir := t.TempDir()
	if err := Prepare(in, dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range in.UpstreamFiles {
		got, err := os.ReadFile(filepath.Join(dir, "debian", "upstream", name))
		if err != nil || string(got) != string(want) {
			t.Errorf("%s: %v %q", name, err, got)
		}
	}
	in.UpstreamFiles = map[string][]byte{"../rules": []byte("x")}
	if err := Prepare(in, t.TempDir()); err == nil {
		t.Error("nombre con ruta aceptado")
	}
}

// Un componente sustituye al directorio del mismo nombre que traiga el .orig:
// no quedan archivos del vendor/ de upstream (specs/013, research D4).
func TestScriptReplacesUpstreamComponentDir(t *testing.T) {
	root := t.TempDir()
	write := func(rel, data string) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("up/x-1/main.go", "package main\n")
	write("up/x-1/vendor/modules.txt", "upstream\n")
	write("up/x-1/vendor/old/old.go", "package old\n")
	write("comp/vendor/modules.txt", "verificado\n")
	write("in/debian/control", "Source: x\n")
	write("bin/dpkg-source", "#!/bin/sh\ntouch x.dsc x.debian.tar.xz\n")
	if err := os.MkdirAll(filepath.Join(root, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{
		{"-czf", filepath.Join(root, "in/x_1.orig.tar.gz"), "-C", filepath.Join(root, "up"), "x-1"},
		{"-cf", filepath.Join(root, "in/x_1.orig-vendor.tar.xz"), "-C", filepath.Join(root, "comp"), "vendor"},
	} {
		if out, err := exec.Command("tar", a...).CombinedOutput(); err != nil {
			t.Fatalf("tar: %v: %s", err, out)
		}
	}
	script := strings.NewReplacer("/build", filepath.Join(root, "build"), "/in/", filepath.Join(root, "in")+"/").Replace(Script)
	cmd := exec.Command("sh", "-c", script, "sh", "x_1.orig.tar.gz", "x-1", filepath.Join(root, "out"))
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+":"+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script: %v: %s", err, out)
	}
	tree := filepath.Join(root, "build", "x-1")
	if b, _ := os.ReadFile(filepath.Join(tree, "vendor", "modules.txt")); string(b) != "verificado\n" {
		t.Errorf("modules.txt = %q", b)
	}
	if _, err := os.Stat(filepath.Join(tree, "vendor", "old")); !os.IsNotExist(err) {
		t.Error("quedó vendor/old de upstream")
	}
	if _, err := os.Stat(filepath.Join(tree, "main.go")); err != nil {
		t.Error(err)
	}
}
