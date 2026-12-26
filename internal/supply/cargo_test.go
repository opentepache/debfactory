package supply

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/cargolock"
	"debfactory/internal/manifest"
)

const testCommit = "0123456789abcdef0123456789abcdef01234567"

// fakeCrate es un crate del fetcher falso.
type fakeCrate struct {
	name, version, dir string
	git                bool
	files              map[string]string // sin Cargo.toml (se genera)
}

func (c fakeCrate) id() string { return c.name + " " + c.version }

func (c fakeCrate) cargoToml() string {
	return fmt.Sprintf("[package]\nname = %q\nversion = %q\n", c.name, c.version)
}

// crateBytes es el .crate de un crate de crates.io (tar.gz determinista).
func (c fakeCrate) crateBytes() []byte {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	all := maps.Clone(c.files)
	all["Cargo.toml"] = c.cargoToml()
	all[".gitignore"] = "/target\n" // cargo vendor lo omite
	for _, name := range slices.Sorted(maps.Keys(all)) {
		tw.WriteHeader(&tar.Header{Name: c.name + "-" + c.version + "/" + name, Mode: 0o644, Size: int64(len(all[name])), Typeflag: tar.TypeReg})
		tw.Write([]byte(all[name]))
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

func (c fakeCrate) checksum() string {
	return fmt.Sprintf("%x", sha256.Sum256(c.crateBytes()))
}

// fakeCargo hace de cargo vendor, git y cargo tree.
type fakeCargo struct {
	crates   []fakeCrate
	cache    string
	trees    map[string]string // args unidos -> salida de cargo tree
	treeArgs []string
	clones   int
	// Para provocar fallos.
	editVendor func(out string)
	editCrate  func(name string, data []byte) []byte
	editClone  func(dst string)
	cloneHead  string
}

func (f *fakeCargo) Cache() string { return f.cache }

func (f *fakeCargo) Vendor(_ context.Context, _, out string) error {
	reg := filepath.Join(f.cache, "registry", "cache", "index.crates.io-0000000000000000")
	os.MkdirAll(reg, 0o755)
	for _, c := range f.crates {
		dir := filepath.Join(out, c.dir)
		files := maps.Clone(c.files)
		files["Cargo.toml"] = c.cargoToml()
		sums := map[string]string{}
		for name, body := range files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(body), 0o644)
			sums[name] = fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
		}
		ck := &cargolock.Checksum{Files: sums}
		if !c.git {
			s := c.checksum()
			ck.Package = &s
			data := c.crateBytes()
			if f.editCrate != nil {
				data = f.editCrate(c.name, data)
			}
			os.WriteFile(filepath.Join(reg, c.name+"-"+c.version+".crate"), data, 0o644)
		}
		cargolock.WriteChecksum(filepath.Join(dir, ".cargo-checksum.json"), ck)
	}
	if f.editVendor != nil {
		f.editVendor(out)
	}
	return nil
}

func (f *fakeCargo) Clone(_ context.Context, url, commit, dst string) (string, error) {
	f.clones++
	os.MkdirAll(dst, 0o755)
	os.WriteFile(filepath.Join(dst, "Cargo.toml"), []byte("[workspace]\nmembers = [\"crates/*\"]\n"), 0o644)
	os.WriteFile(filepath.Join(dst, "LICENSE"), []byte("MIT License\n"), 0o644)
	for _, c := range f.crates {
		if !c.git {
			continue
		}
		dir := filepath.Join(dst, "crates", c.name)
		os.MkdirAll(dir, 0o755)
		// En el repositorio la versión viene del workspace.
		os.WriteFile(filepath.Join(dir, "Cargo.toml"), []byte("[package]\nname = \""+c.name+"\"\nversion.workspace = true\n"), 0o644)
		for name, body := range c.files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(body), 0o644)
		}
		os.WriteFile(filepath.Join(dir, "README.md"), []byte("no vendorizado\n"), 0o644)
	}
	if f.editClone != nil {
		f.editClone(dst)
	}
	if f.cloneHead != "" {
		return f.cloneHead, nil
	}
	return commit, nil
}

func (f *fakeCargo) Tree(_ context.Context, _, vendor, config string, args []string) ([]byte, error) {
	key := strings.Join(args, " ")
	f.treeArgs = append(f.treeArgs, key)
	if !strings.Contains(config, `directory = ""`) {
		return nil, errors.New("config sin el directorio a llenar")
	}
	out, ok := f.trees[key]
	if !ok {
		return nil, fmt.Errorf("cargo tree inesperado: %s", key)
	}
	return []byte(out), nil
}

// cargoProject es un fuente con su Cargo.lock y un fetcher falso: itoa,
// foo en dos versiones, un crate de git y windows-sys, que solo es de
// Windows.
func cargoProject(t *testing.T) (string, *fakeCargo) {
	t.Helper()
	crates := []fakeCrate{
		{name: "foo", version: "0.1.0", dir: "foo-0.1.0", files: map[string]string{"src/lib.rs": "pub fn a() {}\n", "LICENSE-MIT": "MIT\n"}},
		{name: "foo", version: "0.2.0", dir: "foo", files: map[string]string{"src/lib.rs": "pub fn b() {}\n", "LICENSE-MIT": "MIT\n"}},
		{name: "gitdep", version: "0.1.0", dir: "gitdep", git: true, files: map[string]string{"src/lib.rs": "pub fn g() {}\n"}},
		{name: "itoa", version: "1.0.11", dir: "itoa", files: map[string]string{"src/lib.rs": "pub fn i() {}\n", "LICENSE-MIT": "MIT\n"}},
		{name: "windows-sys", version: "0.59.0", dir: "windows-sys", files: map[string]string{"src/lib.rs": "// mucho código\n", "lib/x.lib": "binario"}},
	}
	src := t.TempDir()
	writeFiles(t, src, map[string]string{"Cargo.toml": "[package]\nname = \"hello\"\nversion = \"1.0.0\"\n",
		"src/main.rs": "fn main() {}\n"})
	tree := "hello v1.0.0 (/src)\nfoo v0.1.0\nfoo v0.2.0\nitoa v1.0.11\ngitdep v0.1.0 (https://example.com/r?rev=abc#01234567)\nitoa v1.0.11 (*)\n"
	f := &fakeCargo{crates: crates, cache: t.TempDir(), trees: map[string]string{
		"--target aarch64-unknown-linux-gnu": tree,
		"--target x86_64-unknown-linux-gnu":  tree,
	}}
	f.writeLock(t, src)
	return src, f
}

// writeLock escribe el Cargo.lock del fuente con los checksums de los crates.
func (f *fakeCargo) writeLock(t *testing.T, src string) {
	var lockb strings.Builder
	lockb.WriteString("version = 4\n")
	for _, c := range f.crates {
		fmt.Fprintf(&lockb, "\n[[package]]\nname = %q\nversion = %q\n", c.name, c.version)
		if c.git {
			fmt.Fprintf(&lockb, "source = \"git+https://example.com/r?rev=abc#%s\"\n", testCommit)
		} else {
			fmt.Fprintf(&lockb, "source = %q\nchecksum = %q\n", cargolock.CratesIO, c.checksum())
		}
	}
	lockb.WriteString("\n[[package]]\nname = \"hello\"\nversion = \"1.0.0\"\n")
	writeFiles(t, src, map[string]string{"Cargo.lock": lockb.String()})
}

func resolveFake(t *testing.T, src string, f *fakeCargo, o CargoOptions) (*CargoResult, string, error) {
	t.Helper()
	work := t.TempDir()
	if o.Label == "" {
		o.Label = "hello 1.0.0"
	}
	if o.Builds == nil {
		o.Builds = []cargolock.Build{{Name: "main", DefaultFeatures: true}}
	}
	out := filepath.Join(work, "vendor")
	r, err := ResolveCargoCrates(context.Background(), src, f, out, filepath.Join(work, "git"), o)
	return r, out, err
}

// TestResolveCargoCrates (specs/014, research D3 y D4): todo verifica, los
// crates van por (nombre, versión), windows-sys queda como stub y el
// resultado es reproducible.
func TestResolveCargoCrates(t *testing.T) {
	src, f := cargoProject(t)
	r, out, err := resolveFake(t, src, f, CargoOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range r.Deps {
		ids = append(ids, d.Name+" "+d.Version+" "+strings.SplitN(d.Hash, ":", 2)[0])
	}
	if strings.Join(ids, ", ") != "foo 0.1.0 sha256, foo 0.2.0 sha256, gitdep 0.1.0 git, itoa 1.0.11 sha256" {
		t.Errorf("deps: %v", ids)
	}
	itoa := r.Deps[3]
	if itoa.URL != "https://static.crates.io/crates/itoa/itoa-1.0.11.crate" || itoa.SHA256 != f.crates[3].checksum() ||
		itoa.Hash != "sha256:"+itoa.SHA256 {
		t.Errorf("itoa: %+v", itoa)
	}
	g := r.Deps[2]
	if g.URL != "https://example.com/r#"+testCommit || g.Hash != "git:"+testCommit || len(g.SHA256) != 64 {
		t.Errorf("gitdep: %+v", g)
	}
	if r.Dirs["foo 0.1.0"] != "foo-0.1.0" || r.Dirs["foo 0.2.0"] != "foo" || r.Stubs != 1 || r.Git != 1 ||
		r.GitRoots[testCommit] == "" {
		t.Errorf("resultado: %+v", r)
	}
	if !strings.Contains(r.Replacement, `directory = "../vendor"`) || !strings.Contains(r.Replacement, `[source."git+https://example.com/r?rev=abc"]`) {
		t.Errorf("sustitución:\n%s", r.Replacement)
	}
	// windows-sys: stub con el Cargo.toml, lib.rs vacío y checksum sin archivos.
	stub := filepath.Join(out, "windows-sys")
	var files []string
	filepath.WalkDir(stub, func(p string, d os.DirEntry, err error) error {
		if !d.IsDir() {
			rel, _ := filepath.Rel(stub, p)
			files = append(files, rel)
		}
		return nil
	})
	if strings.Join(files, " ") != ".cargo-checksum.json Cargo.toml src/lib.rs" {
		t.Errorf("stub: %v", files)
	}
	ck, _ := os.ReadFile(filepath.Join(stub, ".cargo-checksum.json"))
	if string(ck) != `{"files":{},"package":"`+f.crates[4].checksum()+`"}` {
		t.Errorf("checksum del stub: %s", ck)
	}
	if lib, _ := os.ReadFile(filepath.Join(stub, "src", "lib.rs")); len(lib) != 0 {
		t.Errorf("lib.rs del stub: %q", lib)
	}
	if !slices.Equal(f.treeArgs, []string{"--target aarch64-unknown-linux-gnu", "--target x86_64-unknown-linux-gnu"}) {
		t.Errorf("cargo tree: %v", f.treeArgs)
	}
	// Dos corridas dan el mismo árbol.
	sha1, _ := TreeSHA256(out)
	_, out2, err := resolveFake(t, src, f, CargoOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sha2, _ := TreeSHA256(out2); sha1 != sha2 {
		t.Errorf("no reproducible: %s frente a %s", sha1, sha2)
	}
}

// TestResolveCargoClosure: la unión de dos compilaciones; un crate de git
// fuera del cierre no se clona; deps.remove y la reproducibilidad.
func TestResolveCargoClosure(t *testing.T) {
	src, f := cargoProject(t)
	f.trees = map[string]string{
		"--target wasm32-wasip1 -p plugin":                                  "plugin v0.1.0 (/src/plugin)\nitoa v1.0.11\n",
		"--target aarch64-unknown-linux-gnu -p hello --no-default-features": "hello v1.0.0 (/src)\nfoo v0.2.0\n",
		"--target x86_64-unknown-linux-gnu -p hello --no-default-features":  "hello v1.0.0 (/src)\nfoo v0.2.0\nserde_derive v1.0.0 (proc-macro)\n",
	}
	f.crates[1].files["tests/a.dll"] = "MZ\x90\x00"
	f.writeLock(t, src)
	o := CargoOptions{Builds: []cargolock.Build{
		{Name: "plugins", Targets: []string{"wasm32-wasip1"}, Packages: []string{"plugin"}, DefaultFeatures: true},
		{Name: "main", Packages: []string{"hello"}},
	}, Remove: []manifest.PathReason{{Path: "foo/tests/", Reason: "test fixtures"}}}
	r, out, err := resolveFake(t, src, f, o)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range r.Deps {
		ids = append(ids, d.Name+" "+d.Version)
	}
	if strings.Join(ids, ", ") != "foo 0.2.0, itoa 1.0.11" || r.Stubs != 3 || f.clones != 0 || r.Git != 0 || r.Removed != 1 {
		t.Errorf("deps %v, stubs %d, clones %d, git %d, quitados %d", ids, r.Stubs, f.clones, r.Git, r.Removed)
	}
	ck, _ := cargolock.ReadChecksum(filepath.Join(out, "foo", ".cargo-checksum.json"))
	if _, ok := ck.Files["tests/a.dll"]; ok {
		t.Error("tests/a.dll sigue en .cargo-checksum.json")
	}
	if raw, _ := os.ReadFile(filepath.Join(out, "foo", ".cargo-checksum.json")); !bytes.HasPrefix(raw, []byte(`{"files":{"Cargo.toml":`)) {
		t.Errorf("claves sin ordenar: %s", raw)
	}
	sha1, _ := TreeSHA256(out)
	_, out2, err := resolveFake(t, src, f, o)
	if err != nil {
		t.Fatal(err)
	}
	if sha2, _ := TreeSHA256(out2); sha1 != sha2 {
		t.Error("no reproducible con stubs y deps.remove")
	}
	// Sin quitarlo, el binario del cierre falla.
	o.Remove = nil
	_, _, err = resolveFake(t, src, f, o)
	if err == nil || !strings.Contains(err.Error(), "crate foo 0.2.0: foo/tests/a.dll es un binario precompilado (extensión .dll); quítalo en deps.remove") {
		t.Errorf("binario en el cierre: %v", err)
	}
	// Quitar algo de un stub es un error.
	o.Remove = []manifest.PathReason{{Path: "windows-sys/lib/x.lib", Reason: "windows import library"}}
	if _, _, err := resolveFake(t, src, f, o); err == nil || !strings.Contains(err.Error(), "deps.remove[0]: windows-sys/lib/x.lib no está en el cierre") {
		t.Errorf("remove en un stub: %v", err)
	}
}

// TestResolveCargoFailures: los fallos de verificación del contrato §3.
func TestResolveCargoFailures(t *testing.T) {
	type tc struct {
		edit func(src string, f *fakeCargo)
		o    CargoOptions
		want string
	}
	cases := map[string]tc{
		"hash del .crate": {edit: func(_ string, f *fakeCargo) {
			f.editCrate = func(name string, b []byte) []byte {
				if name == "itoa" {
					return append(b, 0)
				}
				return b
			}
		}, want: "crate itoa 1.0.11: Cargo.lock dice "},
		"archivo distinto al .crate": {edit: func(_ string, f *fakeCargo) {
			f.editVendor = func(out string) { os.WriteFile(filepath.Join(out, "itoa", "src", "lib.rs"), []byte("otro"), 0o644) }
		}, want: "crate itoa 1.0.11: src/lib.rs no coincide con el .crate"},
		"archivo de más en un crate": {edit: func(_ string, f *fakeCargo) {
			f.editVendor = func(out string) { os.WriteFile(filepath.Join(out, "itoa", "build.rs"), []byte("x"), 0o644) }
		}, want: "crate itoa 1.0.11: build.rs no está en el .crate"},
		"git distinto": {edit: func(_ string, f *fakeCargo) {
			f.editClone = func(dst string) {
				os.WriteFile(filepath.Join(dst, "crates", "gitdep", "src", "lib.rs"), []byte("otro"), 0o644)
			}
		}, want: "crate gitdep 0.1.0 (git " + testCommit + "): src/lib.rs no coincide con el commit"},
		"git de más": {edit: func(_ string, f *fakeCargo) {
			f.editVendor = func(out string) { os.WriteFile(filepath.Join(out, "gitdep", "extra.rs"), []byte("x"), 0o644) }
		}, want: "crate gitdep 0.1.0 (git " + testCommit + "): extra.rs no está en el commit"},
		"rev-parse distinto": {edit: func(_ string, f *fakeCargo) { f.cloneHead = strings.Repeat("f", 40) },
			want: "el clon de https://example.com/r está en ffff"},
		"commit corto": {edit: func(src string, _ *fakeCargo) {
			b, _ := os.ReadFile(filepath.Join(src, "Cargo.lock"))
			os.WriteFile(filepath.Join(src, "Cargo.lock"), bytes.Replace(b, []byte("#"+testCommit), []byte("#0123456"), 1), 0o644)
		}, want: "crate gitdep 0.1.0: el origen git git+https://example.com/r?rev=abc#0123456 no fija un commit completo"},
		"fuente con vendor y cargo-vendor": {edit: func(src string, _ *fakeCargo) {
			os.MkdirAll(filepath.Join(src, "vendor"), 0o755)
			os.MkdirAll(filepath.Join(src, "cargo-vendor"), 0o755)
		}, want: "el fuente de hello 1.0.0 ya trae vendor/ y cargo-vendor/; no queda directorio para los crates"},
		"sin Cargo.lock": {edit: func(src string, _ *fakeCargo) { os.Remove(filepath.Join(src, "Cargo.lock")) },
			want: "el fuente de hello 1.0.0 no trae Cargo.lock"},
		"sin crates externos": {edit: func(src string, _ *fakeCargo) {
			os.WriteFile(filepath.Join(src, "Cargo.lock"), []byte("version = 4\n\n[[package]]\nname = \"hello\"\nversion = \"1.0.0\"\n"), 0o644)
		}, want: "hello 1.0.0: no hay crates externos que vendorizar; quita deps del manifiesto"},
		"binario en el fuente": {edit: func(src string, _ *fakeCargo) {
			writeFiles(t, src, map[string]string{"assets/hello.wasm": "\x00asm\x01"})
		}, want: "el fuente de hello 1.0.0 trae un binario precompilado: assets/hello.wasm (wasm); decláralo en regenerated"},
		"regenerated que no existe": {o: CargoOptions{Regenerated: []manifest.PathReason{{Path: "assets/plugins/", Reason: "rebuilt by debian/rules"}}},
			want: "regenerated[0]: assets/plugins/ no está en el fuente"},
	}
	cfg := map[string]string{
		"source":        "[source.crates-io]\nreplace-with = \"m\"\n",
		"patch":         "[patch.crates-io]\nfoo = { path = \"x\" }\n",
		"linker":        "[target.x86_64-unknown-linux-gnu]\nlinker = \"clang\"\n",
		"env CC":        "[env]\nCC = \"/opt/cc\"\n",
		"rustflags -C":  "[build]\nrustflags = [\"-C\", \"linker=/x\"]\n",
		"fuse-ld":       "[target.x86_64-unknown-linux-gnu]\nrustflags = [\"-Clink-arg=-fuse-ld=mold\"]\n",
		"build.rustc":   "[build]\nrustc-wrapper = \"sccache\"\n",
		"env wrapper":   "[env]\nFOO_WRAPPER = \"x\"\n",
		"registries":    "[registries.mio]\nindex = \"sparse+https://x/\"\n",
		"net":           "[net]\ngit-fetch-with-cli = true\n",
		"cargo sin ext": "",
	}
	for name, body := range cfg {
		file, content := ".cargo/config.toml", body
		if name == "cargo sin ext" {
			file, content = ".cargo/config", "[source.x]\nregistry = \"y\"\n"
		}
		key := strings.Split(strings.SplitN(content, "\n", 2)[0], "]")[0][1:]
		cases["config "+name] = tc{edit: func(src string, _ *fakeCargo) { writeFiles(t, src, map[string]string{file: content}) },
			want: "el fuente de hello 1.0.0 trae " + file + " con " + key}
	}
	// include traería otra configuración que la revisión no ve; link-args
	// (plural) también cambia el enlazador.
	for name, c := range map[string][2]string{
		"include":   {"include = [\"extra.toml\"]\n", "include"},
		"link-args": {"[build]\nrustflags = [\"-C\", \"link-args=-fuse-ld=lld\"]\n", "build.rustflags"},
	} {
		cases["config "+name] = tc{edit: func(src string, _ *fakeCargo) {
			writeFiles(t, src, map[string]string{".cargo/config.toml": c[0]})
		}, want: "el fuente de hello 1.0.0 trae .cargo/config.toml con " + c[1]}
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src, f := cargoProject(t)
			if c.edit != nil {
				c.edit(src, f)
			}
			_, _, err := resolveFake(t, src, f, c.o)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v\nse esperaba %q", err, c.want)
			}
		})
	}
	// Lo que sí se admite: un archivo que falta, Cargo.toml de git distinto,
	// rustflags sin enlazador, [alias] y un binario declarado en regenerated.
	src, f := cargoProject(t)
	f.editVendor = func(out string) { os.Remove(filepath.Join(out, "itoa", "LICENSE-MIT")) }
	writeFiles(t, src, map[string]string{
		".cargo/config.toml": "[build]\nrustflags = [\"-C\", \"target-cpu=x86-64-v2\"]\n\n[alias]\nxtask = \"run -p xtask --\"\n",
		"assets/hello.wasm":  "\x00asm\x01",
	})
	r, _, err := resolveFake(t, src, f, CargoOptions{Regenerated: []manifest.PathReason{{Path: "assets/hello.wasm", Reason: "rebuilt by debian/rules"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Regenerated != 1 {
		t.Errorf("regenerados: %d", r.Regenerated)
	}
}

// TestStubManifest: el Cargo.toml de un stub pierde los objetivos [[bin]],
// [[example]], [[test]] y [[bench]] (sin ruta, cargo buscaría sus archivos) y
// conserva lo demás.
func TestStubManifest(t *testing.T) {
	in := "[package]\nname = \"dotenvy\"\nversion = \"0.15.7\"\n\n[lib]\nname = \"dotenvy\"\n\n" +
		"[[bin]]\nname = \"dotenvy\"\nrequired-features = [\"cli\"]\n\n[[example]]\nname = \"x\"\n\n" +
		"[ [test] ]\nname = \"t\"\n\n[dependencies.clap]\nversion = \"4\"\noptional = true\n\n[[bench]]\nname = \"b\"\n"
	want := "[package]\nname = \"dotenvy\"\nversion = \"0.15.7\"\n\n[lib]\nname = \"dotenvy\"\n\n" +
		"[dependencies.clap]\nversion = \"4\"\noptional = true\n\n"
	if got := string(stubManifest([]byte(in))); got != want {
		t.Errorf("stubManifest:\n%s\nse esperaba:\n%s", got, want)
	}
}
