package cargolock

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/testutil"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testutil.RepoRoot(), "testdata", "cargo", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseLock(t *testing.T) {
	for _, f := range []string{"Cargo.lock", "Cargo.v3.lock"} {
		t.Run(f, func(t *testing.T) {
			pkgs, err := ParseLock(fixture(t, f))
			if err != nil {
				t.Fatal(err)
			}
			if len(pkgs) != 5 {
				t.Fatalf("paquetes = %d", len(pkgs))
			}
			var names []string
			kinds := map[string]SourceKind{}
			for _, p := range pkgs {
				names = append(names, p.Name+" "+p.Version)
				kinds[p.Name] = p.Source.Kind()
			}
			want := []string{"foo 0.1.0", "foo 0.2.0", "gitdep 0.1.0", "hello 1.0.0", "itoa 1.0.11"}
			if !slices.Equal(names, want) {
				t.Errorf("paquetes = %v", names)
			}
			if kinds["foo"] != Registry || kinds["gitdep"] != Git || kinds["hello"] != Local {
				t.Errorf("orígenes = %v", kinds)
			}
			if pkgs[4].Checksum != "49f1f14873335454500d59611f1cf4a4b0f786f9ac11f4312a78e4cf2566695b" {
				t.Errorf("checksum = %q", pkgs[4].Checksum)
			}
			g := pkgs[2].Source
			if u, err := g.GitURL(); err != nil || u != "https://example.com/r" {
				t.Errorf("GitURL = %q, %v", u, err)
			}
			if c, err := g.GitCommit(); err != nil || c != "0123456789abcdef0123456789abcdef01234567" {
				t.Errorf("GitCommit = %q, %v", c, err)
			}
		})
	}
}

func TestParseLockErrores(t *testing.T) {
	cases := map[string]string{
		"sin versión":   "[[package]]\nname = \"a\"\nversion = \"1\"\n",
		"versión vieja": "version = 2\n",
		"sin nombre":    "version = 4\n[[package]]\nversion = \"1\"\n",
		"registro sin checksum": "version = 4\n[[package]]\nname = \"a\"\nversion = \"1\"\n" +
			"source = \"registry+https://github.com/rust-lang/crates.io-index\"\n",
		"toml roto": "version = 4\n[[package]\n",
	}
	for name, data := range cases {
		if _, err := ParseLock([]byte(data)); err == nil {
			t.Errorf("%s: se esperaba error", name)
		}
	}
}

func TestGitCommitCorto(t *testing.T) {
	s := Source("git+https://example.com/r?rev=abc#0123456")
	if _, err := s.GitCommit(); err == nil || !strings.Contains(err.Error(), "commit completo") {
		t.Errorf("err = %v", err)
	}
	if Source("sparse+https://otro.example/index/").Kind() != Unknown {
		t.Error("un registro alternativo no es crates.io")
	}
}

func TestRustVersion(t *testing.T) {
	cases := map[string]string{"Cargo.package.toml": "1.95", "Cargo.workspace.toml": "1.95.0", "Cargo.none.toml": ""}
	for f, want := range cases {
		got, err := RustVersion(fixture(t, f))
		if err != nil || got != want {
			t.Errorf("%s: %q, %v (se esperaba %q)", f, got, err, want)
		}
	}
}

func TestCompareRust(t *testing.T) {
	order := []string{"1.80", "1.95", "1.99.1", "1.100.0"}
	for i := range len(order) - 1 {
		if CompareRust(order[i], order[i+1]) >= 0 || CompareRust(order[i+1], order[i]) <= 0 {
			t.Errorf("%s < %s", order[i], order[i+1])
		}
	}
	if CompareRust("1.95", "1.95.0") != 0 {
		t.Error("1.95 = 1.95.0")
	}
}

func TestChecksum(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".cargo-checksum.json")
	if err := os.WriteFile(p, fixture(t, "cargo-checksum.json"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := ReadChecksum(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Files) != 2 || c.Package == nil || *c.Package != "49f1f14873335454500d59611f1cf4a4b0f786f9ac11f4312a78e4cf2566695b" {
		t.Fatalf("%+v", c)
	}
	delete(c.Files, "src/lib.rs")
	if err := WriteChecksum(p, c); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	want := `{"files":{"Cargo.toml":"bbbb"},"package":"49f1f14873335454500d59611f1cf4a4b0f786f9ac11f4312a78e4cf2566695b"}`
	if string(got) != want {
		t.Errorf("escrito:\n%s\nesperado:\n%s", got, want)
	}
	// Crate de git: package null.
	if err := WriteChecksum(p, &Checksum{Files: map[string]string{"b": "2", "a": "1"}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != `{"files":{"a":"1","b":"2"},"package":null}` {
		t.Errorf("git: %s", got)
	}
}

func TestParseTree(t *testing.T) {
	ids, err := ParseTree(fixture(t, "tree.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, id := range ids {
		got = append(got, id.String())
	}
	want := []string{"foo 0.1.0", "foo 0.2.0", "gitdep 0.1.0", "hello 1.0.0", "itoa 1.0.11", "serde_derive 1.0.0"}
	if !slices.Equal(got, want) {
		t.Errorf("ParseTree = %v", got)
	}
	if ids[3].Local != true || ids[0].Local {
		t.Errorf("local: %+v", ids)
	}
	if _, err := ParseTree([]byte("no es una línea\n")); err == nil {
		t.Error("se esperaba error")
	}
}

func TestBuildArgs(t *testing.T) {
	cases := []struct {
		b    Build
		want string
	}{
		{Build{Targets: []string{"wasm32-wasip1"}, Packages: []string{"a", "b"}, DefaultFeatures: true},
			"--target wasm32-wasip1 -p a -p b"},
		{Build{Packages: []string{"z"}, Features: []string{"x", "y"}}, "-p z --no-default-features --features x,y"},
		{Build{DefaultFeatures: true}, ""},
	}
	for _, c := range cases {
		if got := strings.Join(c.b.Args(), " "); got != c.want {
			t.Errorf("%+v: %q (se esperaba %q)", c.b, got, c.want)
		}
	}
}

func TestConfigKeys(t *testing.T) {
	entries, err := ConfigKeys(fixture(t, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		got[e.Key] = strings.Join(e.Values, " ")
	}
	want := map[string]string{
		"source.crates-io.replace-with":             "mirror",
		"source.mirror.registry":                    "sparse+https://mirror.example.com/index/",
		"patch.crates-io.foo.path":                  "../foo",
		"env.CC":                                    "/opt/cc",
		"env.RUST_LOG.value":                        "debug",
		"env.RUST_LOG.force":                        "true",
		"build.rustflags":                           "-C target-cpu=x86-64-v2",
		"target.x86_64-unknown-linux-gnu.linker":    "clang",
		"target.x86_64-unknown-linux-gnu.rustflags": "-Clink-arg=-fuse-ld=mold",
		"alias.xtask":                               "run --package xtask --",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q (se esperaba %q)", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("claves: %v", got)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i-1].Key >= entries[i].Key {
			t.Errorf("no ordenadas: %s, %s", entries[i-1].Key, entries[i].Key)
		}
	}
}

func TestParseTOMLCasos(t *testing.T) {
	ok := []string{
		"a = \"\"\"\nuno\n  dos\"\"\"\n",
		"a = '''\nliteral \\n'''\n",
		"a = [\n  1,\n  2, # c\n]\n",
		"a = { b = 1, c = \"x\" }\n",
		"'clave con espacio' = 1\n\"otra\" = 2\n",
		"[a]\n[a.b]\nc = 1\n",
		"[[x]]\nn = 1\n[[x]]\nn = 2\n[x.sub]\nk = 1\n",
		"a = \"\\u00e9\\t\"\n",
		"a = \"\\U0010FFFF\"\n",
	}
	for _, s := range ok {
		if _, err := parseTOML([]byte(s)); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	bad := []string{"a = 1\na = 2\n", "a = \"sin cerrar\n", "a 1\n", "[a\n", "a = [1 2]\n", "a = \"\\q\"\n", "a = 1 b\n",
		// Fuera de Unicode o sustitutos.
		"a = \"\\UFFFFFFFF\"\n", "a = \"\\U00110000\"\n", "a = \"\\uD800\"\n"}
	for _, s := range bad {
		if _, err := parseTOML([]byte(s)); err == nil {
			t.Errorf("%q: se esperaba error", s)
		}
	}
}

func TestPackageID(t *testing.T) {
	n, v, err := PackageID(fixture(t, "Cargo.package.toml"))
	if err != nil || n != "hello" || v != "1.0.0" {
		t.Errorf("%s %s %v", n, v, err)
	}
	if _, _, err := PackageID(fixture(t, "Cargo.workspace.toml")); err == nil {
		t.Error("version.workspace = true no es literal")
	}
}

func TestSourceReplacement(t *testing.T) {
	pkgs, err := ParseLock(fixture(t, "Cargo.lock"))
	if err != nil {
		t.Fatal(err)
	}
	got := SourceReplacement(pkgs, "../vendor")
	want := `[source.crates-io]
replace-with = "vendored-sources"

[source."git+https://example.com/r?rev=abc"]
git = "https://example.com/r"
rev = "abc"
replace-with = "vendored-sources"

[source.vendored-sources]
directory = "../vendor"
`
	if got != want {
		t.Errorf("SourceReplacement:\n%s\nse esperaba:\n%s", got, want)
	}
	if _, err := parseTOML([]byte(got)); err != nil {
		t.Errorf("no es TOML: %v", err)
	}
}

// TestSourceReplacementCodificado: Cargo.lock v4 codifica la rama o el tag
// de un crate de git; la sustitución lleva el valor decodificado, como
// cargo vendor.
func TestSourceReplacementCodificado(t *testing.T) {
	pkgs := []Package{
		{Name: "a", Version: "1.0.0", Source: "git+https://example.com/a?branch=release%2F1.0#0123456789abcdef0123456789abcdef01234567"},
		{Name: "b", Version: "1.0.0", Source: "git+https://example.com/b?tag=v1.0%2Bmeta#0123456789abcdef0123456789abcdef01234567"},
		// v3 no codifica: un + es un +, no un espacio.
		{Name: "c", Version: "1.0.0", Source: "git+https://example.com/c?tag=v2.0+meta#0123456789abcdef0123456789abcdef01234567"},
	}
	got := SourceReplacement(pkgs, "../vendor")
	for _, want := range []string{"branch = \"release/1.0\"\n", "tag = \"v1.0+meta\"\n", "tag = \"v2.0+meta\"\n",
		`[source."git+https://example.com/a?branch=release%2F1.0"]`} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en:\n%s", want, got)
		}
	}
}
