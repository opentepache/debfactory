package supply

import (
	"archive/tar"
	"bytes"
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"debfactory/internal/fetch"
	"debfactory/internal/manifest"
	"debfactory/internal/testutil"
)

// TestFetchToolchain: sha256 y firma minisign del toolchain; firma de otra
// llave o sha distinto fallan; la extracción deja el binario arriba.
func TestFetchToolchain(t *testing.T) {
	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	tw.WriteHeader(&tar.Header{Name: "zig-x86_64-linux-0.17.0/", Mode: 0o755, Typeflag: tar.TypeDir})
	body := "#!/bin/sh\necho zig\n"
	tw.WriteHeader(&tar.Header{Name: "zig-x86_64-linux-0.17.0/zig", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
	tw.Write([]byte(body))
	tw.Close()
	tarball := tb.Bytes()
	tmp := t.TempDir()
	tf := filepath.Join(tmp, "zig.tar")
	os.WriteFile(tf, tarball, 0o644)
	pub, sigPath := minisignPair(t, 3, tf, "timestamp:1")
	sig, _ := os.ReadFile(sigPath)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".minisig"):
			w.Write(sig)
		case strings.HasSuffix(r.URL.Path, ".tar.xz"):
			w.Write(tarball)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	f := fetch.New(t.TempDir(), time.Minute, testutil.Redirect{Server: srv}).WithHosts("ziglang.org")
	tc := &manifest.Toolchain{Name: "zig", Version: "0.17.0", URL: "https://ziglang.org/download/{{version}}/zig-{{arch}}-linux-{{version}}.tar.xz",
		ArchMap: map[string]string{"amd64": "x86_64", "arm64": "aarch64"},
		Signing: &manifest.Signing{Minisign: &manifest.MinisignSig{Key: pub, File: "https://ziglang.org/download/{{version}}/zig-{{arch}}-linux-{{version}}.tar.xz.minisig"}}}
	ctx := context.Background()
	r, err := FetchToolchain(ctx, f, &Verifier{}, tc, "amd64", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if r.URL != "https://ziglang.org/download/0.17.0/zig-x86_64-linux-0.17.0.tar.xz" || r.SigSHA == "" {
		t.Errorf("resultado = %+v", r)
	}
	// Con el sha del lockfile: sale de la caché y vuelve a verificar la firma.
	if _, err := FetchToolchain(ctx, f, &Verifier{}, tc, "amd64", r.SHA256, r.SigSHA); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := ExtractToolchain(ctx, r.Tarball, dst, "", nil); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(dst, tc.Name)); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("binario: %v", err)
	}
	// Otra llave fijada.
	other, _ := minisignPair(t, 7, filepath.Join(tmp, "otro"), "c")
	tc.Signing.Minisign.Key = other
	if _, err := FetchToolchain(ctx, fetch.New(t.TempDir(), time.Minute, testutil.Redirect{Server: srv}).WithHosts("ziglang.org"), &Verifier{}, tc, "amd64", "", ""); err == nil {
		t.Error("otra llave aceptada")
	}
	// sha del lockfile distinto.
	tc.Signing.Minisign.Key = pub
	if _, err := FetchToolchain(ctx, fetch.New(t.TempDir(), time.Minute, testutil.Redirect{Server: srv}).WithHosts("ziglang.org"), &Verifier{}, tc, "amd64", strings.Repeat("0", 64), ""); err == nil {
		t.Error("sha distinto aceptado")
	}
}

// tarOf escribe un tar con los archivos dados (ruta -> contenido; las rutas
// que terminan en / son directorios).
func tarOf(t *testing.T, path string, files map[string]string) {
	t.Helper()
	var tb bytes.Buffer
	tw := tar.NewWriter(&tb)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		body := files[name]
		if strings.HasSuffix(name, "/") {
			tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Typeflag: tar.TypeDir})
			continue
		}
		mode := int64(0o644)
		if strings.Contains(name, "/bin/") || strings.HasSuffix(name, ".sh") {
			mode = 0o755
		}
		tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	if err := os.WriteFile(path, tb.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// rustInstaller es un instalador oficial de Rust mínimo (research D2).
func rustInstaller(t *testing.T, dir string, withStd bool) string {
	r := "rust-1.99.1-x86_64-unknown-linux-gnu/"
	files := map[string]string{
		r + "rust-installer-version":              "3\n",
		r + "components":                          "rustc\ncargo\nrust-std-x86_64-unknown-linux-gnu\nrust-docs\n",
		r + "install.sh":                          "#!/bin/sh\nexit 1\n",
		r + "rustc/manifest.in":                   "file:bin/rustc\n",
		r + "rustc/bin/rustc":                     "rustc\n",
		r + "rustc/lib/librustc_driver.so":        "so\n",
		r + "cargo/manifest.in":                   "file:bin/cargo\n",
		r + "cargo/bin/cargo":                     "cargo\n",
		r + "rust-docs/manifest.in":               "dir:share/doc\n",
		r + "rust-docs/share/doc/rust/index.html": "docs\n",
	}
	if withStd {
		files[r+"rust-std-x86_64-unknown-linux-gnu/manifest.in"] = "dir:lib/rustlib/x86_64-unknown-linux-gnu\n"
		files[r+"rust-std-x86_64-unknown-linux-gnu/lib/rustlib/x86_64-unknown-linux-gnu/lib/libstd.rlib"] = "std\n"
	}
	p := filepath.Join(dir, "rust.tar.xz")
	tarOf(t, p, files)
	return p
}

// TestExtractRustToolchain (specs/014, research D2): combina rustc, cargo y
// rust-std del host, sin manifest.in, install.sh ni la documentación, y
// añade los componentes extra.
func TestExtractRustToolchain(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	inst := rustInstaller(t, dir, true)
	c := "rust-std-1.99.1-wasm32-wasip1/"
	comp := filepath.Join(dir, "wasm.tar.xz")
	tarOf(t, comp, map[string]string{
		c + "rust-installer-version":             "3\n",
		c + "components":                         "rust-std-wasm32-wasip1\n",
		c + "install.sh":                         "#!/bin/sh\n",
		c + "rust-std-wasm32-wasip1/manifest.in": "dir:lib/rustlib/wasm32-wasip1\n",
		c + "rust-std-wasm32-wasip1/lib/rustlib/wasm32-wasip1/lib/libstd.rlib": "wasm std\n",
	})
	dst := filepath.Join(t.TempDir(), "tc")
	if err := ExtractToolchain(ctx, inst, dst, "x86_64-unknown-linux-gnu", []string{comp}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"bin/rustc", "bin/cargo", "lib/librustc_driver.so",
		"lib/rustlib/x86_64-unknown-linux-gnu/lib/libstd.rlib", "lib/rustlib/wasm32-wasip1/lib/libstd.rlib"} {
		if _, err := os.Stat(filepath.Join(dst, p)); err != nil {
			t.Errorf("falta %s: %v", p, err)
		}
	}
	if st, err := os.Stat(filepath.Join(dst, "bin/cargo")); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("cargo no es ejecutable: %v", err)
	}
	var extra []string
	filepath.WalkDir(dst, func(p string, d os.DirEntry, err error) error {
		if n := d.Name(); n == "manifest.in" || n == "install.sh" || n == "components" || n == "rust-installer-version" || n == "doc" {
			extra = append(extra, p)
		}
		return nil
	})
	if len(extra) > 0 {
		t.Errorf("sobran: %v", extra)
	}
	// Sin la biblioteca estándar del host.
	bad := rustInstaller(t, t.TempDir(), false)
	err := ExtractToolchain(ctx, bad, filepath.Join(t.TempDir(), "tc"), "x86_64-unknown-linux-gnu", nil)
	if err == nil || err.Error() != "el instalador de Rust no trae el componente rust-std-x86_64-unknown-linux-gnu" {
		t.Errorf("sin rust-std: %v", err)
	}
	// Otro triple que el del instalador.
	err = ExtractToolchain(ctx, inst, filepath.Join(t.TempDir(), "tc"), "aarch64-unknown-linux-gnu", nil)
	if err == nil || err.Error() != "el instalador de Rust no trae el componente rust-std-aarch64-unknown-linux-gnu" {
		t.Errorf("otro triple: %v", err)
	}
	// Un componente que no es un instalador de Rust.
	plain := filepath.Join(dir, "plain.tar")
	tarOf(t, plain, map[string]string{"x/y": "z"})
	if err := ExtractToolchain(ctx, inst, filepath.Join(t.TempDir(), "tc"), "x86_64-unknown-linux-gnu", []string{plain}); err == nil {
		t.Error("componente sin components aceptado")
	}
	// Un components con una ruta en vez de un nombre.
	evil := filepath.Join(dir, "evil.tar")
	tarOf(t, evil, map[string]string{"x/rust-installer-version": "3\n", "x/components": "../../fuera\n", "x/manifest.in": ""})
	err = ExtractToolchain(ctx, inst, filepath.Join(t.TempDir(), "tc"), "x86_64-unknown-linux-gnu", []string{evil})
	if err == nil || !strings.Contains(err.Error(), `nombre inválido: "../../fuera"`) {
		t.Errorf("components con ruta: %v", err)
	}
}

// TestFetchToolchainComponents: cada componente se baja y se verifica con la
// llave GPG del toolchain; con los sha del lockfile sale de la caché, y una
// firma de otra llave falla.
func TestFetchToolchainComponents(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("sin gpg")
	}
	gpgHome := func() (func(args ...string) []byte, string) {
		home := t.TempDir()
		gpg := func(args ...string) []byte {
			t.Helper()
			out, err := exec.Command("gpg", append([]string{"--batch", "--homedir", home, "--pinentry-mode", "loopback", "--passphrase", ""}, args...)...).Output()
			if err != nil {
				t.Fatalf("gpg %v: %v", args, err)
			}
			return out
		}
		gpg("--quick-gen-key", "rust <r@example.invalid>", "ed25519", "sign", "never")
		for _, l := range strings.Split(string(gpg("--with-colons", "--list-keys")), "\n") {
			if strings.HasPrefix(l, "fpr:") {
				return gpg, strings.Split(l, ":")[9]
			}
		}
		t.Fatal("sin fingerprint")
		return nil, ""
	}
	gpg, fpr := gpgHome()
	other, _ := gpgHome()
	dir := t.TempDir()
	comp := filepath.Join(dir, "c.tar.xz")
	os.WriteFile(comp, []byte("componente"), 0o644)
	gpg("--detach-sign", "-o", comp+".asc", comp)
	other("--detach-sign", "-o", comp+".bad", comp)
	body, _ := os.ReadFile(comp)
	sig, _ := os.ReadFile(comp + ".asc")
	bad, _ := os.ReadFile(comp + ".bad")
	useBad := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".asc") && useBad:
			w.Write(bad)
		case strings.HasSuffix(r.URL.Path, ".asc"):
			w.Write(sig)
		case strings.HasSuffix(r.URL.Path, ".tar.xz"):
			w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "packages/p"), 0o755)
	os.WriteFile(filepath.Join(root, "packages/p/rust-key.asc"), gpg("--armor", "--export", fpr), 0o644)
	v := &Verifier{Root: root, Pkg: "p"}
	tc := &manifest.Toolchain{Name: "rust", Version: "1.99.1", URL: "https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz",
		ArchMap: map[string]string{"amd64": "x86_64", "arm64": "aarch64"},
		Signing: &manifest.Signing{GPG: &manifest.GPGSig{Fingerprint: fpr, KeyFile: "rust-key.asc", File: "https://static.rust-lang.org/dist/x.asc"}},
		Components: []manifest.ToolchainComponent{{URL: "https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz",
			Signature: "https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz.asc"}}}
	newF := func() *fetch.Fetcher {
		return fetch.New(t.TempDir(), time.Minute, testutil.Redirect{Server: srv}).WithHosts("static.rust-lang.org")
	}
	ctx := context.Background()
	f := newF()
	rs, err := FetchToolchainComponents(ctx, f, v, tc, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := "https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz"
	if len(rs) != 1 || rs[0].URL != u || rs[0].SigURL != u+".asc" || rs[0].SigSHA == "" {
		t.Fatalf("resultado: %+v", rs)
	}
	if _, err := FetchToolchainComponents(ctx, f, v, tc, map[string]string{u: rs[0].SHA256}, map[string]string{u + ".asc": rs[0].SigSHA}); err != nil {
		t.Fatal(err)
	}
	if _, err := FetchToolchainComponents(ctx, f, v, tc, map[string]string{}, nil); err == nil || !strings.Contains(err.Error(), "no está en el lockfile") {
		t.Errorf("sin lockfile: %v", err)
	}
	useBad = true
	if _, err := FetchToolchainComponents(ctx, newF(), v, tc, nil, nil); err == nil {
		t.Error("firma de otra llave aceptada")
	}
}
