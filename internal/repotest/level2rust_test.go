//go:build e2e

package repotest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"debfactory/internal/build"
	"debfactory/internal/container"
	"debfactory/internal/installtest"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/repo"
	"debfactory/internal/srcpkg"
	"debfactory/internal/supply"
	"debfactory/internal/testutil"
)

// TestE2ELevel2Rust (specs/014, US1 a US4): un programa en Rust se fija con
// lock (toolchain oficial con firma GPG, crates de crates.io verificados
// contra Cargo.lock y un crate de git verificado contra su commit), se
// compila dos veces igual sin red con el componente vendor (con stubs para
// los crates fuera del cierre y el archivo precompilado regenerado), se
// publica con su paquete fuente y en un contenedor limpio la guía de
// recompilación da el mismo .deb.
//
// El crate de git es un repositorio bare que la prueba crea con un commit
// determinista (git/make-repo.sh) y monta en /git del contenedor de cargo:
// Cargo.lock lo nombra file:///git/hello-git.git.
func TestE2ELevel2Rust(t *testing.T) {
	ctx := context.Background()
	const name = "tepache-hello-rust"
	fixture := filepath.Join(realRoot, "testdata", "fixtures", "level2-rust")
	gitDir := t.TempDir()
	out, err := exec.Command(filepath.Join(fixture, "git", "make-repo.sh"), filepath.Join(fixture, "git", "hello-git"),
		filepath.Join(gitDir, "hello-git.git")).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "ea182155eae111e306f2bdaa00ab167757f29315" {
		t.Fatalf("repositorio git del fixture: %v\n%s", err, out)
	}
	e := level2EnvFrom(t, fixture)
	os.RemoveAll(filepath.Join(e.Root, "packages", "git"))
	e.CargoFetcher = func(ctx context.Context, toolchain, cache string) (supply.CargoFetcher, func(), error) {
		f, err := supply.NewContainerCargoFetcher(ctx, toolchain, cache)
		if err != nil {
			return nil, nil, err
		}
		f.Mounts = []container.Mount{{Src: gitDir, Dst: "/git", ReadOnly: true}}
		return f, f.Close, nil
	}
	start := time.Now()
	if err := e.Lock(ctx, name, false); err != nil {
		t.Fatal(err)
	}
	lk, err := lock.Read(e.Root, name)
	if err != nil {
		t.Fatal(err)
	}
	entry := lk.Versions["1.0.0"]
	if entry == nil || entry.VendorSHA256 == "" || len(entry.Deps) != 2 ||
		entry.Deps[0].Name != "hello-git" || entry.Deps[0].Hash != "git:ea182155eae111e306f2bdaa00ab167757f29315" ||
		entry.Deps[1].Name != "itoa" || entry.Deps[1].Hash != "sha256:3bd1574e617a9a6c1f8f8181bd7e841e1f20e4277607ef28945765188d6284d4" {
		t.Fatalf("lockfile: %+v", entry)
	}
	if err := e.Build(ctx, name, build.Options{Parallel: true}); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Validate(e.Root, e.Cfg, name)
	if err != nil {
		t.Fatal(err)
	}
	suites := build.Level2Suites(e.Cfg, m)
	if len(suites) != 1 || suites[0].Name != "trixie" {
		t.Fatalf("suites = %v", suites)
	}
	s := suites[0]
	v := m.SuiteVersion(s.Level2Suffix)
	dist := filepath.Join(e.Root, "dist")
	comp := srcpkg.ComponentName(name, m.Version, "vendor")
	if dsc, err := os.ReadFile(filepath.Join(dist, name+"_"+v+".dsc")); err != nil || !strings.Contains(string(dsc), comp) {
		t.Errorf(".dsc sin %s: %v\n%s", comp, err, dsc)
	}

	// Los crates fuera del cierre (windows-sys y los suyos, ryu de la
	// feature extra) son stubs: Cargo.toml, un src/lib.rs vacío y el checksum.
	ls, err := exec.Command("tar", "-tJf", filepath.Join(dist, comp)).CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", comp, err, ls)
	}
	for _, stub := range []string{"ryu", "windows-sys", "windows-targets", "windows_x86_64_gnu"} {
		var files []string
		for _, l := range strings.Split(string(ls), "\n") {
			if f, ok := strings.CutPrefix(l, "vendor/"+stub+"/"); ok && f != "" && !strings.HasSuffix(f, "/") {
				files = append(files, f)
			}
		}
		if strings.Join(files, " ") != ".cargo-checksum.json Cargo.toml src/lib.rs" {
			t.Errorf("%s no es un stub: %v", stub, files)
		}
	}
	if !strings.Contains(string(ls), "vendor/itoa/src/") || !strings.Contains(string(ls), "vendor/hello-git/src/lib.rs") {
		t.Errorf("faltan crates del cierre en %s:\n%s", comp, ls)
	}

	tarball := filepath.Join(dist, name+"_"+v+".debian.tar.xz")
	out, err = exec.Command("tar", "-xJOf", tarball, "debian/upstream/toolchain").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "layout: rust-installer\n") ||
		!strings.Contains(string(out), "gpg_fingerprint: 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE") ||
		!strings.Contains(string(out), ", triple: x86_64-unknown-linux-gnu}") || !strings.Contains(string(out), "regenerated: assets/hello.wasm\n") {
		t.Fatalf("debian/upstream/toolchain: %v\n%s", err, out)
	}
	for _, f := range []string{"debian/upstream/cargo.mk", "debian/upstream/cargo-config.toml", srcpkg.ToolchainKeyPath} {
		if out, err := exec.Command("tar", "-tJf", tarball, f).CombinedOutput(); err != nil {
			t.Fatalf("falta %s en el paquete fuente: %v\n%s", f, err, out)
		}
	}

	// El binario se compiló con 1.99.1 aunque rust-toolchain.toml pide
	// 1.80.0; el .wasm que incluye es el regenerado (8 bytes, se ve al
	// ejecutarlo), no el de upstream (16).
	debs, _ := filepath.Glob(filepath.Join(dist, name+"_"+v+"_amd64.deb"))
	if len(debs) != 1 {
		t.Fatalf(".deb: %v", debs)
	}
	x := t.TempDir()
	if out, err := exec.Command("dpkg-deb", "-x", debs[0], x).CombinedOutput(); err != nil {
		t.Fatalf("dpkg-deb: %v\n%s", err, out)
	}
	bin, err := os.ReadFile(filepath.Join(x, "usr", "bin", name))
	if err != nil {
		t.Fatal(err)
	}
	// El binario va sin .comment (strip); las rutas de pánico de la
	// biblioteca estándar llevan el commit del compilador: el de 1.99.1
	// (git-commit-hash del instalador).
	if !strings.Contains(string(bin), "/rustc/58cf8f9c35b355199727627d07ae34a4e2846d67/") {
		t.Errorf("el binario no se compiló con Rust 1.99.1")
	}
	if _, err := installtest.TestPackage(ctx, e.Root, e.Cfg, m, "amd64", installtest.Options{}, e.Out); err != nil {
		t.Fatal(err)
	}

	rcfg := *e.Cfg
	home, master, sub := testutil.TestKey(t)
	rcfg.Repo.Signing.Masters, rcfg.Repo.Signing.Subkey = []string{master}, sub
	data := t.TempDir()
	if err := os.Symlink(home, filepath.Join(data, "gnupg")); err != nil {
		t.Fatal(err)
	}
	re := &repo.Env{Root: e.Root, DataDir: data, Cfg: &rcfg, Out: e.Out}
	if err := re.Publish(ctx, []string{name}, nil, false); err != nil {
		t.Fatal(err)
	}
	st, _ := repo.ReadState(e.Root)
	if p, ok := st.Find(name, m.DebVersion()); !ok || p.Orig == nil || p.Orig.Components["vendor"].File != comp {
		t.Errorf("estado: %+v", p)
	}
	serveCurrent(t, ctx, re)
	user := guide(t, re)
	rebuild, err := Blocks(filepath.Join(e.Root, "docs", "recompilar-nivel2.md"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := StartClient(ctx, s, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	addRepo(t, ctx, c, re, user)
	run := func(step, block string) string {
		t.Helper()
		block = strings.ReplaceAll(block, "tepache-hello", name)
		out, err := c.Script(ctx, Render(block, rcfg.Repo.URL, TestURL, nil))
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		return out
	}
	run("install", "apt-get install -y tepache-hello")
	if out := run("run", "tepache-hello"); !strings.Contains(out, "hello, from OpenTepache (rust, wasm 8 bytes)") {
		t.Errorf("%s: %s", name, out)
	}
	for _, step := range []string{"srcadd", "source", "builddeps", "toolchain", "rebuild"} {
		out := run(step, rebuild[step])
		if step == "toolchain" && !strings.Contains(out, "firma gpg de 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE verificada") {
			t.Errorf("el paso del toolchain no verificó la firma GPG:\n%s", out)
		}
	}
	if out := run("compare", rebuild["compare"]); !strings.Contains(out, "idéntico al publicado") {
		t.Errorf("la recompilación con el toolchain de Rust no dio el mismo .deb:\n%s", out)
	}
	t.Logf("total %s", time.Since(start).Round(time.Second))
}

// TestE2ELevel2RustSubmodule: el clon con que se verifica un crate de git
// trae sus submódulos (recursivos) en el commit que fija el árbol, como
// cargo, y no deja ningún .git. Los repositorios son locales (file://), así
// que la prueba permite ese protocolo a git; la herramienta no lo hace.
func TestE2ELevel2RustSubmodule(t *testing.T) {
	ctx := context.Background()
	gitDir, work := t.TempDir(), t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "protocol.file.allow=always"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// repo publica un directorio como repositorio bare /git/<n>.git.
	repo := func(n string, files map[string]string, subs map[string]string) string {
		d := filepath.Join(work, n)
		os.MkdirAll(d, 0o755)
		git(d, "init", "-q", "-b", "main")
		for p, c := range files {
			os.MkdirAll(filepath.Dir(filepath.Join(d, p)), 0o755)
			os.WriteFile(filepath.Join(d, p), []byte(c), 0o644)
		}
		for path, sub := range subs {
			git(d, "submodule", "-q", "add", filepath.Join(gitDir, sub+".git"), path)
			git(d, "config", "-f", ".gitmodules", "submodule."+path+".url", "file:///git/"+sub+".git")
		}
		git(d, "add", "-A")
		git(d, "commit", "-q", "-m", n)
		git(work, "clone", "-q", "--bare", d, filepath.Join(gitDir, n+".git"))
		return git(d, "rev-parse", "HEAD")
	}
	repo("inner", map[string]string{"inner.h": "#define INNER 1\n"}, nil)
	repo("lib", map[string]string{"lib.c": "int lib;\n", "COPYING": "MIT\n"}, map[string]string{"inner": "inner"})
	commit := repo("crate", map[string]string{"Cargo.toml": "[package]\nname = \"subcrate\"\nversion = \"0.1.0\"\n", "src/lib.rs": ""},
		map[string]string{"third/lib": "lib"})

	f, err := supply.NewContainerCargoFetcher(ctx, t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Mounts = []container.Mount{{Src: gitDir, Dst: "/git", ReadOnly: true}}
	f.Env = []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=protocol.file.allow", "GIT_CONFIG_VALUE_0=always"}
	dst := filepath.Join(t.TempDir(), "clon")
	got, err := f.Clone(ctx, "file:///git/crate.git", commit, dst)
	if err != nil || got != commit {
		t.Fatalf("Clone: %q, %v", got, err)
	}
	for _, p := range []string{"Cargo.toml", "third/lib/lib.c", "third/lib/COPYING", "third/lib/inner/inner.h"} {
		if _, err := os.Stat(filepath.Join(dst, p)); err != nil {
			t.Errorf("falta %s: %v", p, err)
		}
	}
	filepath.WalkDir(dst, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Name() == ".git" {
			t.Errorf("quedó %s", p)
		}
		return nil
	})
}
