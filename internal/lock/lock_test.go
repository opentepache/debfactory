package lock

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func h(c string) string { return strings.Repeat(c, 64) }

func TestRoundTripDeterministic(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "packages"), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := Read(root, "fnm")
	if err != nil || len(f.Versions) != 0 {
		t.Fatalf("Read sin archivo = %+v, %v", f, err)
	}
	f.Versions["1.39.0"] = &Entry{SourceDateEpoch: 1772810627, LicenseSHA256: h("a"),
		Artifacts: map[string]string{"arm64": h("c"), "amd64": h("b")}}
	f.Versions["1.4.0"] = &Entry{SourceDateEpoch: 1700000000, LicenseSHA256: h("d"), ChecksumsSHA256: h("e"),
		Artifacts: map[string]string{"amd64": h("f"), "arm64": strings.Repeat("ab", 32)}}
	if err := f.Write(root, "fnm"); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(filepath.Join(root, Path("fnm")))
	want := "# Generado por `debfactory lock`; no se edita a mano. Se revisa en el diff de git.\n" +
		"schema: 1\nversions:\n" +
		"  1.4.0:\n    source_date_epoch: 1700000000\n    license_sha256: " + h("d") + "\n" +
		"    checksums_sha256: " + h("e") + "\n    artifacts:\n      amd64: " + h("f") + "\n      arm64: " + strings.Repeat("ab", 32) + "\n" +
		"  1.39.0:\n    source_date_epoch: 1772810627\n    license_sha256: " + h("a") + "\n" +
		"    artifacts:\n      amd64: " + h("b") + "\n      arm64: " + h("c") + "\n"
	if string(first) != want {
		t.Fatalf("salida:\n%s\nse esperaba:\n%s", first, want)
	}
	g, err := Read(root, "fnm")
	if err != nil {
		t.Fatal(err)
	}
	if !g.Versions["1.39.0"].Equal(f.Versions["1.39.0"]) {
		t.Error("la lectura no coincide con lo escrito")
	}
	if err := g.Write(root, "fnm"); err != nil {
		t.Fatal(err)
	}
	second, _ := os.ReadFile(filepath.Join(root, Path("fnm")))
	if string(first) != string(second) {
		t.Error("escribir dos veces da resultados distintos")
	}
}

func TestReadRejects(t *testing.T) {
	cases := map[string]string{
		"hash corto":        "schema: 1\nversions:\n  1.0.0:\n    source_date_epoch: 1\n    license_sha256: abc\n    artifacts: {}\n",
		"campo desconocido": "schema: 1\nversions:\n  1.0.0:\n    source_date_epoch: 1\n    license_sha256: " + h("a") + "\n    sha: x\n",
		"schema":            "schema: 2\nversions: {}\n",
		"fecha":             "schema: 1\nversions:\n  1.0.0:\n    source_date_epoch: 0\n    license_sha256: " + h("a") + "\n",
		"hash de fuente":    "schema: 1\nversions:\n  1.0.0:\n    source_date_epoch: 1\n    license_sha256: " + h("a") + "\n    source_sha256: xyz\n",
		"hash de artefacto": "schema: 1\nversions:\n  1.0.0:\n    source_date_epoch: 1\n    license_sha256: " + h("a") + "\n    artifacts: {amd64: " + h("A") + "}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			os.Mkdir(filepath.Join(root, "packages"), 0o755)
			os.WriteFile(filepath.Join(root, Path("x")), []byte(body), 0o644)
			if _, err := Read(root, "x"); err == nil {
				t.Fatal("se esperaba error")
			}
		})
	}
}

func TestComplete(t *testing.T) {
	e := &Entry{SourceDateEpoch: 1, LicenseSHA256: h("a"), Artifacts: map[string]string{"amd64": h("b")}}
	if err := e.Complete([]string{"amd64", "arm64"}, false); err == nil || !strings.Contains(err.Error(), "artifacts.arm64") {
		t.Errorf("error = %v", err)
	}
	e.Artifacts["arm64"] = h("c")
	if err := e.Complete([]string{"amd64", "arm64"}, true); err == nil || !strings.Contains(err.Error(), "checksums_sha256") {
		t.Errorf("error = %v", err)
	}
	if err := e.Complete([]string{"amd64", "arm64"}, false); err != nil {
		t.Error(err)
	}
}

// TestCompleteSource: nivel 2 (specs/008-source-builds, data-model §1).
func TestCompleteSource(t *testing.T) {
	e := &Entry{SourceDateEpoch: 1, LicenseSHA256: h("a")}
	if err := e.CompleteSource(); err == nil || !strings.Contains(err.Error(), "source_sha256") {
		t.Errorf("error = %v", err)
	}
	e.SourceSHA256 = h("b")
	if err := e.CompleteSource(); err != nil {
		t.Error(err)
	}
	o := *e
	o.SourceSHA256 = h("c")
	if e.Equal(&o) {
		t.Error("Equal ignora source_sha256")
	}
}

// TestPhase009Fields (specs/009, data-model §2): toolchain, dependencias,
// archivo del tag, extras y componente zigdeps.
func TestPhase009Fields(t *testing.T) {
	e := &Entry{SourceDateEpoch: 1, LicenseSHA256: h("a"), SourceSHA256: h("b"), TagArchiveSHA256: h("c"),
		ExtraFiles: map[string]string{"VERSION": h("d")}, Toolchain: map[string]string{"amd64": h("e"), "arm64": h("f")},
		Deps:          []Dep{{URL: "https://x/a.tar.gz", Hash: "a-0.1.0-AAA", SHA256: h("1")}, {URL: "git+https://x/b#c", Hash: "b-0.2.0-BBB", SHA256: h("2")}},
		ZigdepsSHA256: h("3")}
	if err := e.wellFormed(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "packages"), 0o755)
	f := &File{Schema: 1, Versions: map[string]*Entry{"1.4.0": e}}
	if err := f.Write(root, "x"); err != nil {
		t.Fatal(err)
	}
	back, err := Read(root, "x")
	if err != nil {
		t.Fatal(err)
	}
	if !back.Versions["1.4.0"].Equal(e) {
		t.Fatalf("ida y vuelta: %+v", back.Versions["1.4.0"])
	}
	bad := *e
	bad.Deps = []Dep{e.Deps[1], e.Deps[0]}
	if err := bad.wellFormed(); err == nil || !strings.Contains(err.Error(), "ordenadas") {
		t.Errorf("deps desordenadas: %v", err)
	}
	other := *e
	other.Deps = append([]Dep{}, e.Deps...)
	other.Deps[0].SHA256 = h("9")
	if e.Equal(&other) {
		t.Error("Equal ignora deps")
	}
}

// TestPhase013Fields (specs/013, data-model §Lockfile): vendor_sha256,
// versión de módulo, reemplazos locales y la vista de componentes.
func TestPhase013Fields(t *testing.T) {
	e := &Entry{SourceDateEpoch: 1, LicenseSHA256: h("a"), SourceSHA256: h("b"),
		Toolchain: map[string]string{"amd64": h("e")},
		Deps: []Dep{
			{Name: "example.com/b", Version: "v1.2.0", URL: "https://proxy.golang.org/example.com/b/@v/v1.2.0.zip", Hash: "h1:AAA=", SHA256: h("1")},
			{Name: "example.com/a", Version: "v1.0.0", URL: "https://proxy.golang.org/example.com/a/@v/v1.0.0.zip", Hash: "h1:BBB=", SHA256: h("2")},
			{Name: "example.com/local", Version: "v0.0.0"},
			{Name: "example.com/zlocal", Version: "v0.0.0"},
		},
		VendorSHA256: h("3")}
	if err := e.wellFormed(); err != nil {
		t.Fatal(err)
	}
	if c := e.Components(); len(c) != 1 || c["vendor"] != h("3") {
		t.Errorf("Components = %v", c)
	}
	if c := (&Entry{ZigdepsSHA256: h("4")}).Components(); len(c) != 1 || c["zigdeps"] != h("4") {
		t.Errorf("Components zig = %v", c)
	}
	if c := (&Entry{}).Components(); len(c) != 0 {
		t.Errorf("Components vacío = %v", c)
	}
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "packages"), 0o755)
	f := &File{Schema: 1, Versions: map[string]*Entry{"0.7.0": e}}
	if err := f.Write(root, "x"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, Path("x")))
	if !strings.Contains(string(raw), "      - name: example.com/local\n        version: v0.0.0\n") ||
		strings.Contains(string(raw), `url: ""`) {
		t.Errorf("reemplazo local mal escrito:\n%s", raw)
	}
	back, err := Read(root, "x")
	if err != nil {
		t.Fatal(err)
	}
	if !back.Versions["0.7.0"].Equal(e) {
		t.Fatalf("ida y vuelta: %+v", back.Versions["0.7.0"])
	}
	other := *e
	other.VendorSHA256 = h("5")
	if e.Equal(&other) {
		t.Error("Equal ignora vendor_sha256")
	}
	for name, mut := range map[string]func(*Entry){
		"excluyente":       func(x *Entry) { x.ZigdepsSHA256 = h("6") },
		"vendor no sha256": func(x *Entry) { x.VendorSHA256 = "xyz" },
		"local en medio":   func(x *Entry) { x.Deps = []Dep{e.Deps[2], e.Deps[0]} },
		"locales desordenados": func(x *Entry) {
			x.Deps = []Dep{e.Deps[0], e.Deps[3], e.Deps[2]}
		},
	} {
		bad := *e
		mut(&bad)
		if err := bad.wellFormed(); err == nil {
			t.Errorf("%s: se esperaba error", name)
		}
	}
}

// TestZigLockUnchanged: un lockfile con zigdeps_sha256 se escribe igual que
// antes de la fase 013 (sin version ni campos vacíos).
func TestZigLockUnchanged(t *testing.T) {
	e := &Entry{SourceDateEpoch: 1, LicenseSHA256: h("a"),
		Deps:          []Dep{{Name: "a", URL: "https://x/a.tar.gz", Hash: "a-0.1.0-AAA", SHA256: h("c")}},
		ZigdepsSHA256: h("d")}
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "packages"), 0o755)
	if err := (&File{Schema: 1, Versions: map[string]*Entry{"1.0.0": e}}).Write(root, "g"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, Path("g")))
	want := "    deps:\n      - name: a\n        url: https://x/a.tar.gz\n        hash: a-0.1.0-AAA\n        sha256: " + h("c") + "\n    zigdeps_sha256: " + h("d") + "\n"
	if !strings.Contains(string(raw), want) {
		t.Errorf("formato de Zig cambió:\n%s", raw)
	}
}

// TestPhase014Fields (specs/014, data-model §Lockfile): componentes del
// toolchain y crates de cargo ordenados por (nombre, versión).
func TestPhase014Fields(t *testing.T) {
	hx := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	crate := func(n, v string) Dep {
		return Dep{Name: n, Version: v, URL: "https://static.crates.io/crates/" + n + "/" + n + "-" + v + ".crate",
			Hash: "sha256:" + hx(n+v), SHA256: hx(n + v)}
	}
	git := Dep{Name: "gitdep", Version: "0.1.0", URL: "https://example.com/r#0123456789abcdef0123456789abcdef01234567",
		Hash: "git:0123456789abcdef0123456789abcdef01234567", SHA256: h("9")}
	e := &Entry{SourceDateEpoch: 1, LicenseSHA256: h("a"), SourceSHA256: h("b"),
		Toolchain:           map[string]string{"amd64": h("e")},
		ToolchainComponents: map[string]string{"https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz": h("7")},
		Deps:                []Dep{crate("foo", "0.1.0"), crate("foo", "0.2.0"), git, crate("itoa", "1.0.11")},
		VendorSHA256:        h("3")}
	if err := e.wellFormed(); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "packages"), 0o755)
	if err := (&File{Schema: 1, Versions: map[string]*Entry{"0.46.1": e}}).Write(root, "r"); err != nil {
		t.Fatal(err)
	}
	back, err := Read(root, "r")
	if err != nil {
		t.Fatal(err)
	}
	if !back.Versions["0.46.1"].Equal(e) {
		t.Fatalf("ida y vuelta: %+v", back.Versions["0.46.1"])
	}
	other := *e
	other.ToolchainComponents = map[string]string{"https://static.rust-lang.org/x": h("7")}
	if e.Equal(&other) {
		t.Error("Equal ignora toolchain_components")
	}
	for name, mut := range map[string]func(*Entry){
		"componente no sha256": func(x *Entry) { x.ToolchainComponents = map[string]string{"https://x": "abc"} },
		"desordenados":         func(x *Entry) { x.Deps = []Dep{crate("itoa", "1.0.11"), crate("foo", "0.1.0")} },
		"repetidos":            func(x *Entry) { x.Deps = []Dep{crate("foo", "0.1.0"), crate("foo", "0.1.0")} },
		"versiones al revés":   func(x *Entry) { x.Deps = []Dep{crate("foo", "0.2.0"), crate("foo", "0.1.0")} },
		"sin versión":          func(x *Entry) { d := crate("foo", ""); x.Deps = []Dep{d} },
	} {
		bad := *e
		mut(&bad)
		if err := bad.wellFormed(); err == nil {
			t.Errorf("%s: se esperaba error", name)
		}
	}
}
