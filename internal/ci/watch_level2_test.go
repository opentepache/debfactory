package ci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/build"
	"debfactory/internal/ci/citest"
	"debfactory/internal/lock"
	"debfactory/internal/supply"
	"debfactory/internal/testutil"
)

// Pruebas del detector con paquetes de nivel 2 (specs/017-watch-level2): el
// paquete de prueba en Go, con un toolchain falso y un go mod vendor simulado.

const (
	goPkg  = "tepache-hello-go"
	goRepo = "opentepache/tepache-hello-go"
	goPR   = "debfactory/update/tepache-hello-go"
	goMan  = "packages/tepache-hello-go.yaml"
	goLock = "packages/tepache-hello-go.lock.yaml"
)

type watchGo struct {
	*watchFixture
	files     map[string]string // fuente de upstream, sin el directorio raíz
	vendorErr error
	// dropLicenses quita los LICENSE de los módulos vendorizados.
	dropLicenses bool
}

func (g *watchGo) Vendor(_ context.Context, _, out string) error {
	if g.vendorErr != nil {
		return g.vendorErr
	}
	if err := os.CopyFS(out, os.DirFS(filepath.Join(testutil.RepoRoot(), "testdata/gomod/vendor"))); err != nil || !g.dropLicenses {
		return err
	}
	return filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "LICENSE") {
			return os.Remove(p)
		}
		return err
	})
}

func tgz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, n := range slices.Sorted(maps.Keys(files)) {
		mode := int64(0o644)
		if strings.HasSuffix(n, "/bin/go") {
			mode = 0o755
		}
		tw.WriteHeader(&tar.Header{Name: n, Mode: mode, Size: int64(len(files[n])), Typeflag: tar.TypeReg})
		tw.Write([]byte(files[n]))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// newWatchGo publica tepache-hello-go 1.0.0 en main, con su lockfile. deps son
// las dependencias que dice el lockfile de 1.0.0.
func newWatchGo(t *testing.T, deps string) *watchGo {
	t.Helper()
	g := &watchGo{watchFixture: newWatchFixture(t), files: map[string]string{}}
	root := testutil.RepoRoot()
	fix := filepath.Join(root, "testdata/fixtures/level2-go")
	c := g.g.Clone()
	os.RemoveAll(filepath.Join(c.Work, "packages/bob"))
	man, err := os.ReadFile(filepath.Join(fix, goPkg+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// Sin firma del toolchain: la verificación GPG se prueba en internal/supply.
	s := string(man)
	c.Write(goMan, s[:strings.Index(s, "  signing:\n")]+"deps:\n  manager: go\nwatch:\n  auto_merge: true\n")
	filepath.WalkDir(filepath.Join(fix, goPkg), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(fix, p)
			b, _ := os.ReadFile(p)
			c.Write("packages/"+rel, string(b))
		}
		return err
	})
	os.Chmod(filepath.Join(c.Work, "packages", goPkg, "debian/rules"), 0o755)
	h := strings.Repeat("a", 64)
	c.Write(goLock, "schema: 1\nversions:\n  1.0.0:\n    source_date_epoch: 1767225600\n    license_sha256: "+h+
		"\n    source_sha256: "+h+"\n    toolchain:\n      amd64: "+h+"\n    vendor_sha256: "+h+"\n"+deps)
	c.Commit("paquete de nivel 2")
	c.Push()

	src := filepath.Join(root, "testdata/gomod/src")
	filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(src, p)
			b, _ := os.ReadFile(p)
			g.files[filepath.ToSlash(rel)] = string(b)
		}
		return err
	})
	g.files["LICENSE"] = testutil.MITText
	for _, a := range []string{"amd64", "arm64"} {
		g.up.Serve("https://dl.google.com/go/go1.27.5.linux-"+a+".tar.gz", tgz(t, map[string]string{"go/bin/go": "#!/bin/sh\n", "go/VERSION": "go1.27.5\n"}))
	}
	g.env = func(e *build.Env) {
		e.GoFetcher = func(_ context.Context, _, modcache string) (supply.GoFetcher, func(), error) {
			err := os.CopyFS(modcache, os.DirFS(filepath.Join(root, "testdata/gomod")))
			if err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, nil, err
			}
			return g, func() {}, nil
		}
	}
	return g
}

// publish publica una versión: el release no tiene assets (el fuente es el
// archivo del tag).
func (g *watchGo) publish(version string, hoursAgo int) {
	g.t.Helper()
	files := map[string]string{}
	for n, b := range g.files {
		files[goPkg+"-"+version+"/"+n] = b
	}
	g.release(goRepo, version, hoursAgo, func(r *citest.Release) { r.Assets = nil })
	g.up.Serve("https://github.com/"+goRepo+"/archive/refs/tags/v"+version+".tar.gz", tgz(g.t, files))
}

// TestWatchLevel2: US1 y US2; FR-001 a FR-004.
func TestWatchLevel2(t *testing.T) {
	h := strings.Repeat("b", 64)
	g := newWatchGo(t, "    deps:\n      - name: example.com/viejo\n        version: v1.0.0\n        url: https://proxy.golang.org/example.com/viejo/@v/v1.0.0.zip\n        hash: h1:a\n        sha256: "+h+"\n")
	g.publish("1.1.0", 60)
	g.mustCycle(Options{})
	g.wantOut("watch: tepache-hello-go 1.0.0 → 1.1.0: pr-abierto #1")
	pr := g.openPR()
	if pr.AutoMerge {
		t.Error("un PR de nivel 2 activó el auto-merge")
	}
	for _, s := range []string{"| Auto-merge | no (se compila desde el fuente: hay que revisar `debian/`) |", "- Toolchain: go 1.27.5, sin cambios.",
		"**Entran dependencias nuevas**", "<summary>Entran (", "<summary>Salen (1)</summary>\n\n- example.com/viejo v1.0.0"} {
		if !strings.Contains(pr.Body, s) {
			t.Errorf("falta %q en el cuerpo:\n%s", s, pr.Body)
		}
	}
	if diff, _ := g.remoteGit("diff", "--name-only", "main", goPR); diff != goLock+"\n"+goMan {
		t.Errorf("archivos cambiados = %q", diff)
	}
	lk, err := lock.Parse([]byte(g.g.RemoteFile(goPR, goLock)), goLock)
	if err != nil {
		t.Fatal(err)
	}
	if e := lk.Versions["1.1.0"]; e == nil || e.SourceSHA256 == "" || e.VendorSHA256 == "" || len(e.Deps) == 0 || e.Toolchain["amd64"] == "" {
		t.Errorf("lockfile de la rama = %+v", e)
	}
	g.gh.ResetRequests()
	g.mustCycle(Options{Force: true})
	g.wantOut("watch: tepache-hello-go 1.0.0 → 1.1.0: pr-al-día #1")
	if w := g.writes(); len(w) != 0 {
		t.Errorf("un ciclo sin novedades escribió: %v", w)
	}

	// Upstream mueve el tag: al regenerar la rama se nota en el fuente.
	g.files["main.go"] += "// otro\n"
	g.publish("1.1.0", 60)
	g.commitMain("README.md", func(string) string { return "y\n" })
	g.mustCycle(Options{Force: true})
	g.wantOut("notificado watch-tampered #2")
	if is := g.gh.OpenIssues(); len(is) != 1 || !strings.Contains(is[0].Body, "source_sha256: ") {
		t.Errorf("issues = %+v", is)
	}
}

// TestWatchLevel2Failures: US3, FR-005.
func TestWatchLevel2Failures(t *testing.T) {
	for name, c := range map[string]struct {
		edit        func(*watchGo)
		stage, want string
	}{
		"toolchain corto": {func(g *watchGo) {
			g.files["go.mod"] = strings.Replace(g.files["go.mod"], "go 1.27.0", "go 1.28.0", 1)
		}, "watch-toolchain", "1.28.0"},
		"parche que no aplica": {func(g *watchGo) {
			c := g.g.Clone()
			c.Write("packages/"+goPkg+"/debian/patches/series", "x.patch\n")
			c.Write("packages/"+goPkg+"/debian/patches/x.patch", "--- a/main.go\n+++ b/main.go\n@@ -1 +1 @@\n-no existe\n+nada\n")
			c.Commit("parche")
			c.Push()
		}, "watch-source", "x.patch"},
		"go.sum sin un módulo": {func(g *watchGo) { g.files["go.sum"] = "" }, "watch-source", "no está en go.sum"},
		"hash distinto en go.sum": {func(g *watchGo) {
			lines := strings.Split(g.files["go.sum"], "\n")
			for i, l := range lines {
				if f := strings.Fields(l); len(f) == 3 && !strings.HasSuffix(f[1], "/go.mod") {
					lines[i] = f[0] + " " + f[1] + " h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
				}
			}
			g.files["go.sum"] = strings.Join(lines, "\n")
		}, "watch-checksums", "go.sum"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newWatchGo(t, "")
			c.edit(g)
			g.publish("1.1.0", 60)
			g.mustCycle(Options{})
			g.wantOut("notificado " + c.stage + " #1")
			if is := g.gh.OpenIssues(); len(is) != 1 || is[0].Title != "fallo: tepache-hello-go 1.1.0 en "+c.stage || !strings.Contains(is[0].Body, c.want) {
				t.Errorf("issues = %+v", is)
			}
			g.mustCycle(Options{Force: true})
			g.wantOut("ya-notificado #1 (" + c.stage + ")")
		})
	}
	t.Run("dependencias sin licencia: aviso en el PR", func(t *testing.T) {
		g := newWatchGo(t, "")
		g.dropLicenses = true
		g.publish("1.1.0", 60)
		g.mustCycle(Options{})
		if pr := g.openPR(); !strings.Contains(pr.Body, "dependencias sin archivo de licencia (no bloquean): ") {
			t.Errorf("cuerpo:\n%s", pr.Body)
		}
	})
	t.Run("descarga cortada: se reintenta", func(t *testing.T) {
		g := newWatchGo(t, "")
		g.vendorErr = errors.New("connection reset")
		g.publish("1.1.0", 60)
		if err := g.cycle(Options{}); err == nil || !strings.Contains(err.Error(), "connection reset") {
			t.Fatalf("error = %v", err)
		}
		g.vendorErr = nil
		g.mustCycle(Options{Force: true})
		if len(g.gh.OpenPRs()) != 1 {
			t.Error("el ciclo siguiente no propuso la versión")
		}
	})
}

func TestDepChanges(t *testing.T) {
	d := func(n, v string) lock.Dep { return lock.Dep{Name: n, Version: v} }
	added, removed, changed := depChanges(
		[]lock.Dep{d("a", "1"), d("b", "1"), d("c", "1"), d("c", "2")},
		[]lock.Dep{d("a", "1"), d("c", "2"), d("c", "3"), d("d", "1")})
	if !slices.Equal(added, []string{"d 1"}) || !slices.Equal(removed, []string{"b 1"}) || !slices.Equal(changed, []string{"c 1, 2 → 2, 3"}) {
		t.Errorf("entran %v, salen %v, cambian %v", added, removed, changed)
	}
}
