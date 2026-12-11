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
	"debfactory/internal/installtest"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/repo"
	"debfactory/internal/srcpkg"
	"debfactory/internal/testutil"
)

// TestE2ELevel2Go (specs/013, US1 y US3): un programa en Go se fija con
// lock (toolchain oficial con firma GPG y módulos verificados contra go.sum
// en proxy.golang.org), se compila dos veces igual sin red con el componente
// vendor, se publica con su paquete fuente (.orig-vendor y la llave del
// toolchain en debian/upstream), y en un contenedor limpio la guía de
// recompilación da el mismo .deb.
func TestE2ELevel2Go(t *testing.T) {
	ctx := context.Background()
	const name = "tepache-hello-go"
	e := level2EnvFrom(t, filepath.Join(realRoot, "testdata", "fixtures", "level2-go"))
	start := time.Now()
	if err := e.Lock(ctx, name, false); err != nil {
		t.Fatal(err)
	}
	lk, err := lock.Read(e.Root, name)
	if err != nil {
		t.Fatal(err)
	}
	entry := lk.Versions["1.0.0"]
	if entry == nil || entry.VendorSHA256 == "" || len(entry.Deps) != 1 ||
		entry.Deps[0].Name != "github.com/google/shlex" || entry.Deps[0].Hash != "h1:El6M4kTTCOh6aBiKaUGG7oYTSPP8MxqL4YI3kZKwcP4=" {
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
	comp := srcpkg.ComponentName(name, m.Version, "vendor")
	if dsc, err := os.ReadFile(filepath.Join(e.Root, "dist", name+"_"+v+".dsc")); err != nil || !strings.Contains(string(dsc), comp) {
		t.Errorf(".dsc sin %s: %v\n%s", comp, err, dsc)
	}
	tarball := filepath.Join(e.Root, "dist", name+"_"+v+".debian.tar.xz")
	out, err := exec.Command("tar", "-xJOf", tarball, "debian/upstream/toolchain").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "gpg_fingerprint: EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796") ||
		!strings.Contains(string(out), ", asc: https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz.asc}") {
		t.Fatalf("debian/upstream/toolchain: %v\n%s", err, out)
	}
	if out, err := exec.Command("tar", "-tJf", tarball, srcpkg.ToolchainKeyPath).CombinedOutput(); err != nil {
		t.Fatalf("falta %s en el paquete fuente: %v\n%s", srcpkg.ToolchainKeyPath, err, out)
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
	if out := run("run", "tepache-hello"); !strings.Contains(out, "hello, from OpenTepache") {
		t.Errorf("%s: %s", name, out)
	}
	for _, step := range []string{"srcadd", "source", "builddeps", "toolchain", "rebuild"} {
		out := run(step, rebuild[step])
		if step == "toolchain" && !strings.Contains(out, "firma gpg de EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796 verificada") {
			t.Errorf("el paso del toolchain no verificó la firma GPG:\n%s", out)
		}
	}
	if out := run("compare", rebuild["compare"]); !strings.Contains(out, "idéntico al publicado") {
		t.Errorf("la recompilación con el toolchain de Go no dio el mismo .deb:\n%s", out)
	}
	t.Logf("total %s", time.Since(start).Round(time.Second))
}
