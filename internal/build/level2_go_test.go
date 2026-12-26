package build

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"debfactory/internal/config"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/srcbuild"
	"debfactory/internal/srcpkg"
	"debfactory/internal/supply"
)

const (
	goFixture   = "testdata/fixtures/level2-go"
	goSourceURL = "https://github.com/opentepache/tepache-hello-go/archive/refs/tags/v1.0.0.tar.gz"
	goTCURL     = "https://dl.google.com/go/go1.27.5.linux-"
)

// targz arma un tar.gz con los archivos dados (ruta -> contenido).
func targz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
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

// fakeGoFetcher copia el vendor/ y la caché de módulos de testdata/gomod.
type fakeGoFetcher struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeGoFetcher) factory(_ context.Context, toolchain, modcache string) (supply.GoFetcher, func(), error) {
	if _, err := os.Stat(filepath.Join(toolchain, "bin", "go")); err != nil {
		return nil, nil, err
	}
	if err := os.CopyFS(modcache, os.DirFS(filepath.Join(repo, "testdata/gomod"))); err != nil && !os.IsExist(err) {
		return nil, nil, err
	}
	return f, func() {}, nil
}

func (f *fakeGoFetcher) Vendor(_ context.Context, src, out string) error {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	return os.CopyFS(out, os.DirFS(filepath.Join(repo, "testdata/gomod/vendor")))
}

// loadLevel2Go instala el paquete de prueba en Go (sin firma del toolchain:
// la verificación GPG se prueba en internal/supply) y sirve su fuente y un
// toolchain falso con bin/go. goLine cambia la línea go de su go.mod.
func (h *harness) loadLevel2Go(goLine string) (*fakeLevel2, *fakeGoFetcher) {
	h.t.Helper()
	dir := filepath.Join(repo, goFixture)
	if err := os.CopyFS(filepath.Join(h.root, "packages"), os.DirFS(dir)); err != nil {
		h.t.Fatal(err)
	}
	p := filepath.Join(h.root, "packages/tepache-hello-go.yaml")
	m, _ := os.ReadFile(p)
	s := string(m)
	s = s[:strings.Index(s, "  signing:\n")] + "deps:\n  manager: go\n"
	os.WriteFile(p, []byte(s), 0o644)
	os.Chmod(filepath.Join(h.root, "packages/tepache-hello-go/debian/rules"), 0o755)
	files := map[string]string{}
	src := filepath.Join(repo, "testdata/gomod/src")
	filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(path)
		rel, _ := filepath.Rel(src, path)
		files["tepache-hello-go-1.0.0/"+filepath.ToSlash(rel)] = string(b)
		return nil
	})
	lic, _ := os.ReadFile(filepath.Join(repo, "testdata/fixtures/level2/src/tepache-hello-1.0.0/LICENSE"))
	files["tepache-hello-go-1.0.0/LICENSE"] = string(lic)
	if goLine != "" {
		k := "tepache-hello-go-1.0.0/go.mod"
		files[k] = strings.Replace(files[k], "go 1.27.0", goLine, 1)
	}
	h.serve(goSourceURL, targz(h.t, files))
	for _, a := range []string{"amd64", "arm64"} {
		h.serve(goTCURL+a+".tar.gz", targz(h.t, map[string]string{"go/bin/go": "#!/bin/sh\n# " + a + "\n", "go/VERSION": "go1.27.5\n"}))
	}
	f := &fakeLevel2{}
	h.env.SourceGen, h.env.BinaryBuild = f.source, f.build
	g := &fakeGoFetcher{}
	h.env.GoFetcher = g.factory
	return f, g
}

// TestLockAndBuildLevel2Go (specs/013 US1): lock registra el toolchain, los
// módulos y vendor_sha256; build vuelve a verificarlos, arma el componente
// vendor y compila con el entorno del gestor.
func TestLockAndBuildLevel2Go(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	f, g := h.loadLevel2Go("")
	if err := h.env.Lock(ctx, "tepache-hello-go", true); err != nil {
		t.Fatalf("%v\n%s", err, h.errb.String())
	}
	lk, err := lock.Read(h.root, "tepache-hello-go")
	if err != nil {
		t.Fatal(err)
	}
	e := lk.Versions["1.0.0"]
	if e == nil || len(e.Toolchain) != 1 || len(e.Deps) != 4 || e.VendorSHA256 == "" || e.ZigdepsSHA256 != "" {
		t.Fatalf("lockfile: %+v", e)
	}
	if e.Deps[0].Name != "example.com/Upper" || e.Deps[0].Version != "v0.1.0" || !e.Deps[3].Local() {
		t.Errorf("deps = %+v", e.Deps)
	}
	for _, want := range []string{
		"toolchain go 1.27.5: amd64 ",
		"módulos de go: 3 verificados contra go.sum, 1 reemplazos locales (vendor " + e.VendorSHA256 + ")",
		"licencias de los módulos:\n  MIT: example.com/Upper, example.com/a, example.com/old, example.com/local\n",
	} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("falta %q en la salida de lock:\n%s", want, h.out.String())
		}
	}

	var comps []string
	var envs [][]string
	var mu sync.Mutex
	source, build := h.env.SourceGen, h.env.BinaryBuild
	h.env.SourceGen = func(ctx context.Context, s config.Suite, in srcpkg.Input, work string) (*srcbuild.Source, error) {
		mu.Lock()
		for c, p := range in.Components {
			if _, err := os.Stat(p); err == nil {
				comps = append(comps, c)
			}
		}
		mu.Unlock()
		return source(ctx, s, in, work)
	}
	h.env.BinaryBuild = func(ctx context.Context, spec srcbuild.Spec, out string) (*srcbuild.Binary, error) {
		mu.Lock()
		envs = append(envs, spec.Env)
		mu.Unlock()
		return build(ctx, spec, out)
	}
	if err := h.env.Build(ctx, "tepache-hello-go", Options{}); err != nil {
		t.Fatalf("%v\n%s", err, h.errb.String())
	}
	if !slices.Equal(f.sources, []string{"trixie"}) || len(f.builds) != 2 {
		t.Errorf("fuentes %v, compilaciones %v", f.sources, f.builds)
	}
	if !slices.Equal(comps, []string{"vendor"}) {
		t.Errorf("componentes = %v", comps)
	}
	for _, env := range envs {
		if !slices.Equal(env, []string{"GOTOOLCHAIN=local", "GOPROXY=off", "GOWORK=off"}) {
			t.Errorf("entorno de compilación = %v", env)
		}
	}
	if g.calls != 2 {
		t.Errorf("go mod vendor se llamó %d veces (lock y build)", g.calls)
	}
	if _, err := os.Stat(filepath.Join(h.root, "dist", srcpkg.ComponentName("tepache-hello-go", "1.0.0", "vendor"))); err != nil {
		t.Errorf("el componente vendor no llegó a dist/: %v", err)
	}
	rep, err := os.ReadFile(filepath.Join(h.root, "dist", "tepache-hello-go_1.0.0.supply.json"))
	if err != nil || !strings.Contains(string(rep), `"manager": "go"`) || !strings.Contains(string(rep), `"count": 4`) {
		t.Errorf("supply.json: %v\n%s", err, rep)
	}
}

// TestLevel2GoFailures: Go más nuevo que el declarado y un lockfile con el
// componente de otro gestor (research D5, D7).
func TestLevel2GoFailures(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.loadLevel2Go("go 1.99")
	err := h.env.Lock(ctx, "tepache-hello-go", true)
	if err == nil || !strings.Contains(err.Error(),
		"go.mod de tepache-hello-go 1.0.0 pide Go 1.99; el manifiesto declara 1.27.5 (sube toolchain.version y ejecuta lock)") {
		t.Fatalf("Go más nuevo: %v", err)
	}

	h2 := newHarness(t)
	h2.loadLevel2Go("")
	if err := h2.env.Lock(ctx, "tepache-hello-go", true); err != nil {
		t.Fatal(err)
	}
	lk, _ := lock.Read(h2.root, "tepache-hello-go")
	e := lk.Versions["1.0.0"]
	e.ZigdepsSHA256, e.VendorSHA256 = e.VendorSHA256, ""
	if err := lk.Write(h2.root, "tepache-hello-go"); err != nil {
		t.Fatal(err)
	}
	err = h2.env.Build(ctx, "tepache-hello-go", Options{})
	if err == nil || !strings.Contains(err.Error(), "lockfile: tiene zigdeps, el gestor go usa vendor (ejecuta lock)") {
		t.Fatalf("componente de otro gestor: %v", err)
	}
}

// TestLockDiffModules (specs/013 US4): el diff de lock detalla los módulos
// agregados, quitados y con otra versión, y vendor_sha256; un build con un
// lockfile viejo falla porque la lista no coincide.
func TestLockDiffModules(t *testing.T) {
	dep := func(n, v, h string) lock.Dep {
		return lock.Dep{Name: n, Version: v, URL: "https://proxy.golang.org/" + n + "/@v/" + v + ".zip", Hash: h, SHA256: strings.Repeat("a", 64)}
	}
	old := &lock.Entry{Deps: []lock.Dep{dep("example.com/a", "v1.0.0", "h1:A"), dep("example.com/b", "v1.0.0", "h1:B")}, VendorSHA256: strings.Repeat("1", 64)}
	new := &lock.Entry{Deps: []lock.Dep{dep("example.com/a", "v1.1.0", "h1:A2"), dep("example.com/c", "v0.1.0", "h1:C")}, VendorSHA256: strings.Repeat("2", 64)}
	d := strings.Join(diff(old, new), "\n")
	for _, want := range []string{"vendor_sha256:", "deps: 2 → 2", "  ~ example.com/a v1.0.0 → v1.1.0", "  - example.com/b v1.0.0", "  + example.com/c v0.1.0"} {
		if !strings.Contains(d, want) {
			t.Errorf("falta %q en el diff:\n%s", want, d)
		}
	}

	ctx := context.Background()
	h := newHarness(t)
	h.loadLevel2Go("")
	if err := h.env.Lock(ctx, "tepache-hello-go", true); err != nil {
		t.Fatal(err)
	}
	lk, _ := lock.Read(h.root, "tepache-hello-go")
	lk.Versions["1.0.0"].Deps[1].Version = "v0.9.0"
	if err := lk.Write(h.root, "tepache-hello-go"); err != nil {
		t.Fatal(err)
	}
	err := h.env.Build(ctx, "tepache-hello-go", Options{})
	if err == nil || !strings.Contains(err.Error(), "las dependencias resueltas no son las del lockfile") {
		t.Fatalf("build con lockfile viejo: %v", err)
	}
}

// TestToolchainFileGPG (specs/013 US3, contracts §5): con firma GPG,
// debian/upstream/toolchain lleva fingerprint, ruta de la llave y la firma
// .asc de cada arquitectura; con minisign el formato no cambia.
func TestToolchainFileGPG(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join(repo, goFixture, "tepache-hello-go.yaml"))
	m, err := manifest.Parse(data, "packages/tepache-hello-go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	entry := &lock.Entry{Toolchain: map[string]string{"amd64": strings.Repeat("a", 64), "arm64": strings.Repeat("b", 64)}}
	got := toolchainFile(m, entry, []string{"amd64", "arm64"})
	want := "name: go\nversion: 1.27.5\ngpg_fingerprint: EB4C1BFD4F042F6DDDCCEC917721F63BD38B4796\ngpg_key: debian/upstream/toolchain-key.asc\n" +
		"amd64: {url: https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz, sha256: " + strings.Repeat("a", 64) +
		", asc: https://dl.google.com/go/go1.27.5.linux-amd64.tar.gz.asc}\n" +
		"arm64: {url: https://dl.google.com/go/go1.27.5.linux-arm64.tar.gz, sha256: " + strings.Repeat("b", 64) +
		", asc: https://dl.google.com/go/go1.27.5.linux-arm64.tar.gz.asc}\n"
	if got != want {
		t.Errorf("toolchain:\n%s\nse esperaba:\n%s", got, want)
	}
	zdata, _ := os.ReadFile(filepath.Join(repo, "testdata/fixtures/level2-zig/tepache-hello.yaml"))
	zm, err := manifest.Parse(zdata, "packages/tepache-hello.yaml")
	if err != nil {
		t.Fatal(err)
	}
	z := toolchainFile(zm, entry, []string{"amd64"})
	if !strings.Contains(z, "minisign_key: RWSGOq2N") || strings.Contains(z, "gpg_") ||
		!strings.Contains(z, ", minisig: https://ziglang.org/download/0.17.0/zig-x86_64-linux-0.17.0.tar.xz.minisig}") {
		t.Errorf("minisign cambió:\n%s", z)
	}
}
