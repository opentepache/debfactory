package build

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"debfactory/internal/cargolock"
	"debfactory/internal/config"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/srcbuild"
	"debfactory/internal/srcpkg"
	"debfactory/internal/supply"
)

const (
	rustFixture   = "testdata/fixtures/level2-rust"
	rustSourceURL = "https://github.com/opentepache/tepache-hello-rust/archive/refs/tags/v1.0.0.tar.gz"
	rustTCURL     = "https://static.rust-lang.org/dist/rust-1.99.1-x86_64-unknown-linux-gnu.tar.xz"
)

// testCrate es un crate de crates.io sintético: su .crate y su checksum.
type testCrate struct {
	name, version string
	files         map[string]string
}

func (c testCrate) crate() []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	all := map[string]string{"Cargo.toml": fmt.Sprintf("[package]\nname = %q\nversion = %q\n", c.name, c.version)}
	for k, v := range c.files {
		all[k] = v
	}
	for _, n := range slices.Sorted(func(yield func(string) bool) {
		for k := range all {
			if !yield(k) {
				return
			}
		}
	}) {
		tw.WriteHeader(&tar.Header{Name: c.name + "-" + c.version + "/" + n, Mode: 0o644, Size: int64(len(all[n])), Typeflag: tar.TypeReg})
		tw.Write([]byte(all[n]))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func (c testCrate) sum() string { return fmt.Sprintf("%x", sha256.Sum256(c.crate())) }

// fakeCargoFetcher deja en vendor/ los crates sintéticos (itoa y
// windows-sys, que queda como stub) y responde a cargo tree.
type fakeCargoFetcher struct {
	mu        sync.Mutex
	crates    []testCrate
	cache     string
	vendors   int
	toolchain string
}

func (f *fakeCargoFetcher) factory(_ context.Context, toolchain, cache string) (supply.CargoFetcher, func(), error) {
	if _, err := os.Stat(filepath.Join(toolchain, "bin", "cargo")); err != nil {
		return nil, nil, err
	}
	f.mu.Lock()
	f.cache, f.toolchain = cache, toolchain
	f.mu.Unlock()
	return f, func() {}, nil
}

func (f *fakeCargoFetcher) Cache() string { return f.cache }

func (f *fakeCargoFetcher) Vendor(_ context.Context, _, out string) error {
	f.mu.Lock()
	f.vendors++
	f.mu.Unlock()
	reg := filepath.Join(f.cache, "registry", "cache", "index.crates.io-0")
	if err := os.MkdirAll(reg, 0o755); err != nil {
		return err
	}
	for _, c := range f.crates {
		dir := filepath.Join(out, c.name)
		files := map[string]string{"Cargo.toml": fmt.Sprintf("[package]\nname = %q\nversion = %q\n", c.name, c.version)}
		for k, v := range c.files {
			files[k] = v
		}
		sums := map[string]string{}
		for n, body := range files {
			p := filepath.Join(dir, filepath.FromSlash(n))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(body), 0o644)
			sums[n] = fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
		}
		s := c.sum()
		if err := cargolock.WriteChecksum(filepath.Join(dir, ".cargo-checksum.json"), &cargolock.Checksum{Files: sums, Package: &s}); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(reg, c.name+"-"+c.version+".crate"), c.crate(), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeCargoFetcher) Clone(context.Context, string, string, string) (string, error) {
	return "", fmt.Errorf("no hay crates de git en esta prueba")
}

func (f *fakeCargoFetcher) Tree(_ context.Context, _, _, _ string, args []string) ([]byte, error) {
	return []byte("tepache-hello-rust v1.0.0 (/src)\nitoa v1.0.11\n"), nil
}

// loadLevel2Rust instala el paquete de prueba en Rust (sin firma del
// toolchain: la verificación GPG se prueba en internal/supply) con un fuente
// cuyo Cargo.lock fija los crates sintéticos, y sirve un instalador de Rust
// falso. rustVersion cambia el rust-version de su Cargo.toml.
func (h *harness) loadLevel2Rust(rustVersion string, extra ...map[string]string) (*fakeLevel2, *fakeCargoFetcher) {
	h.t.Helper()
	dir := filepath.Join(repo, rustFixture)
	if err := os.CopyFS(filepath.Join(h.root, "packages"), os.DirFS(dir)); err != nil {
		h.t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(h.root, "packages", "src"))
	os.RemoveAll(filepath.Join(h.root, "packages", "git"))
	p := filepath.Join(h.root, "packages/tepache-hello-rust.yaml")
	m, _ := os.ReadFile(p)
	s := string(m)
	s = s[:strings.Index(s, "  signing:\n")] + s[strings.Index(s, "deps:\n"):]
	os.WriteFile(p, []byte(s), 0o644)
	os.Chmod(filepath.Join(h.root, "packages/tepache-hello-rust/debian/rules"), 0o755)
	crates := []testCrate{
		{name: "itoa", version: "1.0.11", files: map[string]string{"src/lib.rs": "pub struct Buffer;\n", "LICENSE-MIT": mitText}},
		{name: "windows-sys", version: "0.59.0", files: map[string]string{"src/lib.rs": "// windows\n", "lib/x.lib": "!<arch>\n"}},
	}
	files := map[string]string{}
	src := filepath.Join(dir, "src")
	filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(path)
		rel, _ := filepath.Rel(src, path)
		files[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	root := "tepache-hello-rust-1.0.0/"
	var lk strings.Builder
	lk.WriteString("version = 4\n")
	for _, c := range crates {
		fmt.Fprintf(&lk, "\n[[package]]\nname = %q\nversion = %q\nsource = %q\nchecksum = %q\n", c.name, c.version, cargolock.CratesIO, c.sum())
	}
	lk.WriteString("\n[[package]]\nname = \"tepache-hello-rust\"\nversion = \"1.0.0\"\n")
	files[root+"Cargo.lock"] = lk.String()
	files[root+"Cargo.toml"] = "[package]\nname = \"tepache-hello-rust\"\nversion = \"1.0.0\"\nrust-version = \"" + rustVersion + "\"\n"
	for _, x := range extra {
		for k, v := range x {
			files[root+k] = v
		}
	}
	h.serve(rustSourceURL, targz(h.t, files))
	r := "rust-1.99.1-x86_64-unknown-linux-gnu/"
	h.serve(rustTCURL, targz(h.t, map[string]string{
		r + "rust-installer-version": "3\n",
		r + "components":             "rustc\ncargo\nrust-std-x86_64-unknown-linux-gnu\n",
		r + "rustc/bin/rustc":        "rustc\n",
		r + "cargo/bin/cargo":        "cargo\n",
		r + "rust-std-x86_64-unknown-linux-gnu/lib/rustlib/x86_64-unknown-linux-gnu/lib/libstd.rlib": "std\n",
	}))
	f := &fakeLevel2{}
	h.env.SourceGen, h.env.BinaryBuild = f.source, f.build
	c := &fakeCargoFetcher{crates: crates}
	h.env.CargoFetcher = c.factory
	return f, c
}

// TestLockAndBuildLevel2Rust (specs/014 US1 y US2): lock registra el
// toolchain, los crates del cierre y vendor_sha256; build los vuelve a
// verificar, arma el componente vendor con cargo.mk y cargo-config.toml, y
// compila con el entorno de cargo y las rutas regeneradas.
func TestLockAndBuildLevel2Rust(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	f, c := h.loadLevel2Rust("1.95")
	if err := h.env.Lock(ctx, "tepache-hello-rust", true); err != nil {
		t.Fatalf("%v\n%s", err, h.errb.String())
	}
	lk, err := lock.Read(h.root, "tepache-hello-rust")
	if err != nil {
		t.Fatal(err)
	}
	e := lk.Versions["1.0.0"]
	if e == nil || len(e.Toolchain) != 1 || len(e.Deps) != 1 || e.VendorSHA256 == "" || e.ZigdepsSHA256 != "" {
		t.Fatalf("lockfile: %+v", e)
	}
	if d := e.Deps[0]; d.Name != "itoa" || d.Version != "1.0.11" || d.Hash != "sha256:"+d.SHA256 ||
		d.URL != "https://static.crates.io/crates/itoa/itoa-1.0.11.crate" {
		t.Errorf("deps = %+v", e.Deps)
	}
	for _, want := range []string{
		"toolchain rust 1.99.1: amd64 " + e.Toolchain["amd64"] + " (sin firma)",
		"crates: 1 verificados contra Cargo.lock (1 de crates.io, 0 de git), 1 fuera del cierre como stubs (vendor " + e.VendorSHA256 + ")",
		"compilaciones: main (linux, 1 paquete)",
		"regenerados del fuente (regenerated): 1 archivos en 1 rutas",
		"licencias de los crates:\n  MIT: itoa\n",
	} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("falta %q en la salida de lock:\n%s", want, h.out.String())
		}
	}

	var comps []string
	var upstream map[string][]byte
	var specs []srcbuild.Spec
	var mu sync.Mutex
	source, build := h.env.SourceGen, h.env.BinaryBuild
	h.env.SourceGen = func(ctx context.Context, s config.Suite, in srcpkg.Input, work string) (*srcbuild.Source, error) {
		mu.Lock()
		for c, p := range in.Components {
			if _, err := os.Stat(p); err == nil {
				comps = append(comps, c)
			}
		}
		upstream = in.UpstreamFiles
		if !strings.Contains(in.Toolchain, "layout: rust-installer\n") || !strings.Contains(in.Toolchain, ", triple: x86_64-unknown-linux-gnu}") ||
			!strings.Contains(in.Toolchain, "regenerated: assets/hello.wasm\n") {
			t.Errorf("debian/upstream/toolchain:\n%s", in.Toolchain)
		}
		mu.Unlock()
		return source(ctx, s, in, work)
	}
	h.env.BinaryBuild = func(ctx context.Context, spec srcbuild.Spec, out string) (*srcbuild.Binary, error) {
		mu.Lock()
		specs = append(specs, spec)
		if _, err := os.Stat(filepath.Join(spec.Toolchain, "lib/rustlib/x86_64-unknown-linux-gnu/lib/libstd.rlib")); err != nil {
			t.Errorf("toolchain sin combinar: %v", err)
		}
		mu.Unlock()
		return build(ctx, spec, out)
	}
	if err := h.env.Build(ctx, "tepache-hello-rust", Options{}); err != nil {
		t.Fatalf("%v\n%s", err, h.errb.String())
	}
	if !slices.Equal(f.sources, []string{"trixie"}) || len(f.builds) != 2 || c.vendors != 2 {
		t.Errorf("fuentes %v, compilaciones %v, vendors %d", f.sources, f.builds, c.vendors)
	}
	if !slices.Equal(comps, []string{"vendor"}) {
		t.Errorf("componentes = %v", comps)
	}
	if mk := string(upstream["cargo.mk"]); !strings.Contains(mk, "\nCARGO_BUILD_MAIN := -p tepache-hello-rust\n") {
		t.Errorf("cargo.mk:\n%s", mk)
	}
	if cfg := string(upstream["cargo-config.toml"]); !strings.Contains(cfg, "[source.crates-io]\nreplace-with = \"vendored-sources\"\n") ||
		!strings.Contains(cfg, "directory = \"../vendor\"\n") {
		t.Errorf("cargo-config.toml:\n%s", cfg)
	}
	for _, s := range specs {
		if !slices.Equal(s.Env, []string{"CARGO_NET_OFFLINE=true"}) || !slices.Equal(s.Regenerated, []string{"assets/hello.wasm"}) {
			t.Errorf("compilación: env %v, regenerated %v", s.Env, s.Regenerated)
		}
	}
	rep, err := os.ReadFile(filepath.Join(h.root, "dist", "tepache-hello-rust_1.0.0.supply.json"))
	if err != nil || !strings.Contains(string(rep), `"manager": "cargo"`) || !strings.Contains(string(rep), `"count": 1`) ||
		!strings.Contains(string(rep), `"regenerated": 1`) {
		t.Errorf("supply.json: %v\n%s", err, rep)
	}
}

// TestLevel2RustUpstreamVendor (specs/017, FR-006): un fuente con su propio
// vendor/ lo conserva; los crates van en el componente cargo-vendor, que queda
// en el lockfile y en la configuración de cargo.
func TestLevel2RustUpstreamVendor(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.loadLevel2Rust("1.95", map[string]string{"vendor/axoasset/README.md": "copia de upstream\n"})
	if err := h.env.Lock(ctx, "tepache-hello-rust", true); err != nil {
		t.Fatalf("%v\n%s", err, h.errb.String())
	}
	lk, err := lock.Read(h.root, "tepache-hello-rust")
	if err != nil {
		t.Fatal(err)
	}
	e := lk.Versions["1.0.0"]
	if e.VendorDir != "cargo-vendor" || e.Components()["cargo-vendor"] != e.VendorSHA256 || len(e.Components()) != 1 {
		t.Fatalf("lockfile: %+v", e)
	}
	var mu sync.Mutex
	var comps []string
	var cfg string
	source := h.env.SourceGen
	h.env.SourceGen = func(ctx context.Context, s config.Suite, in srcpkg.Input, work string) (*srcbuild.Source, error) {
		mu.Lock()
		for c := range in.Components {
			comps = append(comps, c)
		}
		cfg = string(in.UpstreamFiles["cargo-config.toml"])
		mu.Unlock()
		return source(ctx, s, in, work)
	}
	if err := h.env.Build(ctx, "tepache-hello-rust", Options{}); err != nil {
		t.Fatalf("%v\n%s", err, h.errb.String())
	}
	if !slices.Equal(comps, []string{"cargo-vendor"}) || !strings.Contains(cfg, "directory = \"../cargo-vendor\"\n") {
		t.Errorf("componentes = %v\n%s", comps, cfg)
	}

	// Un lockfile que diga otro directorio no vale.
	e.VendorDir = ""
	if err := lk.Write(h.root, "tepache-hello-rust"); err != nil {
		t.Fatal(err)
	}
	if err := h.env.Build(ctx, "tepache-hello-rust", Options{}); err == nil || !strings.Contains(err.Error(), "el componente cargo-vendor da") {
		t.Errorf("directorio distinto: %v", err)
	}
}

// TestLevel2RustFailures: Rust más nuevo que el declarado, un lockfile con el
// componente de otro gestor y un debian/rules sin la variable de la
// compilación (research D5, D7).
func TestLevel2RustFailures(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.loadLevel2Rust("1.100")
	err := h.env.Lock(ctx, "tepache-hello-rust", true)
	if err == nil || !strings.Contains(err.Error(),
		"Cargo.toml de tepache-hello-rust 1.0.0 pide Rust 1.100; el manifiesto declara 1.99.1 (sube toolchain.version y ejecuta lock)") {
		t.Fatalf("Rust más nuevo: %v", err)
	}

	h2 := newHarness(t)
	h2.loadLevel2Rust("1.80")
	if err := h2.env.Lock(ctx, "tepache-hello-rust", true); err != nil {
		t.Fatal(err)
	}
	lk, _ := lock.Read(h2.root, "tepache-hello-rust")
	e := lk.Versions["1.0.0"]
	e.ZigdepsSHA256, e.VendorSHA256 = e.VendorSHA256, ""
	if err := lk.Write(h2.root, "tepache-hello-rust"); err != nil {
		t.Fatal(err)
	}
	err = h2.env.Build(ctx, "tepache-hello-rust", Options{})
	if err == nil || !strings.Contains(err.Error(), "lockfile: tiene zigdeps, el gestor cargo usa vendor (ejecuta lock)") {
		t.Fatalf("componente de otro gestor: %v", err)
	}

	h3 := newHarness(t)
	h3.loadLevel2Rust("1.80")
	rules := filepath.Join(h3.root, "packages/tepache-hello-rust/debian/rules")
	b, _ := os.ReadFile(rules)
	os.WriteFile(rules, bytes.ReplaceAll(b, []byte("$(CARGO_BUILD_MAIN)"), []byte("-p tepache-hello-rust")), 0o755)
	err = h3.env.Lock(ctx, "tepache-hello-rust", true)
	if err == nil || !strings.Contains(err.Error(), "falta: $(CARGO_BUILD_MAIN)") {
		t.Fatalf("rules sin la variable: %v", err)
	}
}

// TestLevel2RustPatches: lock aplica debian/patches antes de revisar la
// configuración de cargo y vendorizar. El fuente trae un .cargo/config.toml
// con un enlazador para Windows: sin parches lock falla; con el parche del
// fixture, que lo quita, pasa y lo dice.
func TestLevel2RustPatches(t *testing.T) {
	ctx := context.Background()
	cfg, err := os.ReadFile(filepath.Join(repo, rustFixture, "src/tepache-hello-rust-1.0.0/.cargo/config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	extra := map[string]string{".cargo/config.toml": string(cfg)}
	h := newHarness(t)
	h.loadLevel2Rust("1.80", extra)
	os.RemoveAll(filepath.Join(h.root, "packages/tepache-hello-rust/debian/patches"))
	err = h.env.Lock(ctx, "tepache-hello-rust", true)
	if err == nil || !strings.Contains(err.Error(), "trae .cargo/config.toml con target.x86_64-pc-windows-gnu.linker") {
		t.Fatalf("sin parche: %v", err)
	}
	h2 := newHarness(t)
	h2.loadLevel2Rust("1.80", extra)
	if err := h2.env.Lock(ctx, "tepache-hello-rust", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h2.out.String(), "parches de debian/patches aplicados antes de resolver las dependencias: no-windows-linker.patch") {
		t.Errorf("salida de lock:\n%s", h2.out.String())
	}
}

// TestCargoMk: una variable por compilación, ordenadas; las de Linux sin
// --target (research D5).
func TestCargoMk(t *testing.T) {
	no := false
	m := &manifest.Manifest{Deps: &manifest.Deps{Manager: "cargo", Builds: []manifest.CargoBuild{
		{Name: "zellij", Packages: []string{"zellij"}, DefaultFeatures: &no, Features: []string{"a", "b"}},
		{Name: "web-plugins", Targets: []string{"wasm32-wasip1"}, Packages: []string{"x", "y"}},
	}}}
	got := cargoMk(m)
	want := "CARGO_BUILD_WEB_PLUGINS := --target wasm32-wasip1 -p x -p y\nCARGO_BUILD_ZELLIJ := -p zellij --no-default-features --features a,b\n"
	if !strings.HasSuffix(got, want) || !strings.HasPrefix(got, "# ") {
		t.Errorf("cargo.mk:\n%s", got)
	}
}

// TestToolchainFileRust (contracts/level2-rust.md §5): layout, triple por
// arquitectura, una línea por componente y por ruta regenerada.
func TestToolchainFileRust(t *testing.T) {
	data, _ := os.ReadFile(filepath.Join(repo, rustFixture, "tepache-hello-rust.yaml"))
	m, err := manifest.Parse(data, "packages/tepache-hello-rust.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m.Toolchain.Components = []manifest.ToolchainComponent{{URL: "https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz",
		Signature: "https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz.asc"}}
	a, b, c := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	u := "https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz"
	entry := &lock.Entry{Toolchain: map[string]string{"amd64": a, "arm64": b}, ToolchainComponents: map[string]string{u: c}}
	got := toolchainFile(m, entry, []string{"amd64", "arm64"})
	d := "https://static.rust-lang.org/dist/rust-1.99.1-"
	want := "name: rust\nversion: 1.99.1\nlayout: rust-installer\ngpg_fingerprint: 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE\ngpg_key: debian/upstream/toolchain-key.asc\n" +
		"amd64: {url: " + d + "x86_64-unknown-linux-gnu.tar.xz, sha256: " + a + ", asc: " + d + "x86_64-unknown-linux-gnu.tar.xz.asc, triple: x86_64-unknown-linux-gnu}\n" +
		"arm64: {url: " + d + "aarch64-unknown-linux-gnu.tar.xz, sha256: " + b + ", asc: " + d + "aarch64-unknown-linux-gnu.tar.xz.asc, triple: aarch64-unknown-linux-gnu}\n" +
		"component: {url: " + u + ", sha256: " + c + ", asc: " + u + ".asc}\n" +
		"regenerated: assets/hello.wasm\n"
	if got != want {
		t.Errorf("toolchain:\n%s\nse esperaba:\n%s", got, want)
	}
}

// TestLockDiffCrates: el diff detalla un crate con dos versiones y los
// componentes del toolchain.
func TestLockDiffCrates(t *testing.T) {
	dep := func(n, v string) lock.Dep {
		return lock.Dep{Name: n, Version: v, URL: supply.CratesURL(n, v), Hash: "sha256:" + strings.Repeat("a", 64), SHA256: strings.Repeat("a", 64)}
	}
	u := "https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz"
	old := &lock.Entry{Deps: []lock.Dep{dep("foo", "0.1.0"), dep("foo", "0.2.0")}}
	new := &lock.Entry{Deps: []lock.Dep{dep("foo", "0.2.0")}, ToolchainComponents: map[string]string{u: strings.Repeat("c", 64)}}
	d := strings.Join(diff(old, new), "\n")
	for _, want := range []string{"  ~ foo 0.1.0, 0.2.0 → 0.2.0", "toolchain_components." + u + ":  → " + strings.Repeat("c", 64)} {
		if !strings.Contains(d, want) {
			t.Errorf("falta %q en el diff:\n%s", want, d)
		}
	}
}

// TestLockDiffCargoUpdate (specs/014 US5): al subir de versión, el diff de
// lock muestra el crate agregado, el quitado, el que cambia de versión, el de
// git con otro commit y vendor_sha256; un build con el lockfile viejo falla.
func TestLockDiffCargoUpdate(t *testing.T) {
	crate := func(n, v string) lock.Dep {
		return lock.Dep{Name: n, Version: v, URL: supply.CratesURL(n, v), Hash: "sha256:" + strings.Repeat("a", 64), SHA256: strings.Repeat("a", 64)}
	}
	git := func(c string) lock.Dep {
		return lock.Dep{Name: "hello-git", Version: "0.1.0", URL: "https://example.com/r#" + c, Hash: "git:" + c, SHA256: strings.Repeat("b", 64)}
	}
	a, b := strings.Repeat("1", 40), strings.Repeat("2", 40)
	old := &lock.Entry{Deps: []lock.Dep{git(a), crate("itoa", "1.0.11"), crate("ryu", "1.0.0")}, VendorSHA256: strings.Repeat("1", 64)}
	new := &lock.Entry{Deps: []lock.Dep{git(b), crate("itoa", "1.0.19"), crate("memchr", "2.7.0")}, VendorSHA256: strings.Repeat("2", 64)}
	d := strings.Join(diff(old, new), "\n")
	for _, want := range []string{"vendor_sha256:", "deps: 3 → 3",
		"  ~ hello-git 0.1.0 (git 111111111111) → 0.1.0 (git 222222222222)", "  ~ itoa 1.0.11 → 1.0.19",
		"  + memchr 2.7.0", "  - ryu 1.0.0"} {
		if !strings.Contains(d, want) {
			t.Errorf("falta %q en el diff:\n%s", want, d)
		}
	}

	ctx := context.Background()
	h := newHarness(t)
	h.loadLevel2Rust("1.80")
	if err := h.env.Lock(ctx, "tepache-hello-rust", true); err != nil {
		t.Fatal(err)
	}
	lk, _ := lock.Read(h.root, "tepache-hello-rust")
	lk.Versions["1.0.0"].Deps[0].Version = "1.0.10"
	if err := lk.Write(h.root, "tepache-hello-rust"); err != nil {
		t.Fatal(err)
	}
	err := h.env.Build(ctx, "tepache-hello-rust", Options{})
	if err == nil || !strings.Contains(err.Error(), "las dependencias resueltas no son las del lockfile") {
		t.Fatalf("build con lockfile viejo: %v", err)
	}
}
