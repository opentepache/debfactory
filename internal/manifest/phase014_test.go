package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rustTail es el final de un manifiesto en Rust como el de Zellij
// (contracts/level2-rust.md §1).
const rustTail = `toolchain:
  name: rust
  version: 1.99.1
  url: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz
  arch_map: {amd64: x86_64, arm64: aarch64}
  signing:
    gpg:
      fingerprint: 108F66205EAEB0AAA8DD5E1C85AB96E6FA1BE5FE
      key_file: rust-key.asc
      file: https://static.rust-lang.org/dist/rust-{{version}}-{{arch}}-unknown-linux-gnu.tar.xz.asc
  components:
    - url: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz
      signature: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz.asc
deps:
  manager: cargo
  builds:
    - name: plugins
      targets: [wasm32-wasip1]
      packages: [about, bars]
    - name: zellij
      packages: [zellij]
      default_features: false
      features: [plugins_from_target, web_server_capability]
  remove:
    - {path: aws-lc-sys/builder/prebuilt-nasm/, reason: Windows NASM objects; Linux builds the assembly sources}
regenerated:
  - path: zellij-utils/assets/plugins/
    reason: prebuilt plugins; debian/rules builds them from default-plugins/
license_exceptions:
  - dependency: wasmi
    licenses: [MIT]
    reason: the crate on crates.io ships no license text; the text is in its repository
    repo_file: licenses/wasmi-LICENSE-MIT
`

func rustManifest(t *testing.T) string {
	t.Helper()
	g := readGoFixture(t)
	return g[:strings.Index(g, "toolchain:\n")] + rustTail
}

// TestRustManifest: el manifiesto del contrato pasa el schema y las reglas, y
// se decodifica completo (specs/014, data-model §Manifiesto).
func TestRustManifest(t *testing.T) {
	m, err := Parse([]byte(rustManifest(t)), "packages/tepache-hello-go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(m, repoConfig(t), nil); err != nil {
		t.Fatal(err)
	}
	d := m.Deps
	if d.Manager != "cargo" || len(d.Builds) != 2 || len(d.Remove) != 1 || len(m.Regenerated) != 1 ||
		len(m.Toolchain.Components) != 1 {
		t.Fatalf("decodificación: %+v", d)
	}
	bs := m.CargoBuilds()
	if bs[0].Name != "plugins" || !bs[0].DefaultFeatures || bs[1].DefaultFeatures ||
		strings.Join(bs[1].Args(), " ") != "-p zellij --no-default-features --features plugins_from_target,web_server_capability" {
		t.Errorf("compilaciones: %+v", bs)
	}
	u, err := m.Toolchain.ComponentURL(m.Toolchain.Components[0].URL)
	if err != nil || u != "https://static.rust-lang.org/dist/rust-std-1.99.1-wasm32-wasip1.tar.xz" {
		t.Errorf("componente: %s, %v", u, err)
	}
	// Sin builds: la compilación implícita main.
	m.Deps.Builds = nil
	if bs := m.CargoBuilds(); len(bs) != 1 || bs[0].Name != "main" || !bs[0].DefaultFeatures || len(bs[0].Args()) != 0 {
		t.Errorf("implícita: %+v", bs)
	}
}

// TestPhase014Rules: los errores de validación de contracts/level2-rust.md §1.
func TestPhase014Rules(t *testing.T) {
	r := rustManifest(t)
	g := readGoFixture(t)
	rep := func(old, new string) string {
		if !strings.Contains(r, old) {
			t.Fatalf("el manifiesto no contiene %q", old)
		}
		return strings.Replace(r, old, new, 1)
	}
	cases := map[string]struct{ src, want string }{
		"cargo con toolchain go": {rep("  name: rust\n", "  name: go\n"),
			"deps.manager: con manager cargo, toolchain.name debe ser rust (es go)"},
		"builds sin cargo": {g + "  builds:\n    - name: main\n", "deps.builds: solo aplica con manager cargo"},
		"remove sin cargo": {g + "  remove:\n    - {path: a/b, reason: not needed by the build}\n",
			"deps.remove: solo aplica con manager cargo"},
		"regenerated sin cargo": {g + "regenerated:\n  - {path: a.wasm, reason: rebuilt by debian/rules}\n",
			"regenerated: en esta fase solo aplica con deps.manager cargo"},
		"skip con cargo": {rep("  manager: cargo\n", "  manager: cargo\n  skip: {foo: only needed on windows}\n"),
			"deps.skip: no aplica con manager cargo (usa deps.remove para quitar archivos)"},
		"exclude_paths con cargo": {rep("  manager: cargo\n", "  manager: cargo\n  exclude_paths: [examples/]\n"),
			"deps.exclude_paths: no aplica con manager cargo (usa deps.remove para quitar archivos)"},
		"nombre repetido": {rep("    - name: zellij\n", "    - name: plugins\n"), "deps.builds[1].name: plugins repetido"},
		"objetivo sin rust-std": {rep("targets: [wasm32-wasip1]", "targets: [wasm32-unknown-unknown]"),
			"deps.builds[0].targets: wasm32-unknown-unknown necesita rust-std-wasm32-unknown-unknown en toolchain.components"},
		"componente con arch": {rep("rust-std-{{version}}-wasm32-wasip1.tar.xz\n", "rust-std-{{version}}-{{arch}}.tar.xz\n"),
			"toolchain.components[0].url: sin {{arch}}"},
		"componente de otro host": {rep("url: https://static.rust-lang.org/dist/rust-std", "url: https://example.com/dist/rust-std"),
			"toolchain.components[0].url: debe venir del mismo sitio que el toolchain (static.rust-lang.org)"},
		"componente sin firma": {rep("      signature: https://static.rust-lang.org/dist/rust-std-{{version}}-wasm32-wasip1.tar.xz.asc\n", ""),
			"toolchain.components[0].signature: obligatoria: el toolchain se firma con gpg"},
		"remove con ..": {rep("path: aws-lc-sys/builder/prebuilt-nasm/", "path: aws-lc-sys/../x"),
			`deps.remove[0].path: ruta inválida "aws-lc-sys/../x"`},
		"remove con comodín": {rep("path: aws-lc-sys/builder/prebuilt-nasm/", "path: aws-lc-sys/*.obj"),
			`deps.remove[0].path: ruta inválida "aws-lc-sys/*.obj"`},
		"remove sin crate": {rep("path: aws-lc-sys/builder/prebuilt-nasm/", "path: aws-lc-sys/"),
			`deps.remove[0].path: ruta inválida "aws-lc-sys/"`},
		"regenerated en debian": {rep("path: zellij-utils/assets/plugins/", "path: debian/x"),
			`regenerated[0].path: ruta inválida "debian/x"`},
		"regenerated en vendor": {rep("path: zellij-utils/assets/plugins/", "path: vendor/x"),
			`regenerated[0].path: ruta inválida "vendor/x"`},
		"regenerated absoluto": {rep("path: zellij-utils/assets/plugins/", "path: /etc/x"),
			`regenerated[0].path: ruta inválida "/etc/x"`},
		"componentes sin rust": {strings.Replace(g, "      file: https://dl.google.com/go/go{{version}}.linux-{{arch}}.tar.gz.asc\n",
			"      file: https://dl.google.com/go/go{{version}}.linux-{{arch}}.tar.gz.asc\n  components:\n    - {url: https://dl.google.com/go/x.tar.gz, signature: https://dl.google.com/go/x.tar.gz.asc}\n", 1),
			"toolchain.components: solo aplica al toolchain rust"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m, err := Parse([]byte(c.src), "packages/tepache-hello-go.yaml")
			if err != nil {
				t.Fatalf("no pasa el schema: %v", err)
			}
			err = Check(m, repoConfig(t), nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v\nse esperaba %q", err, c.want)
			}
		})
	}
	// El schema rechaza un motivo corto y un nombre de compilación inválido.
	for name, src := range map[string]string{
		"motivo corto":     rep("reason: Windows NASM objects; Linux builds the assembly sources", "reason: no"),
		"nombre":           rep("    - name: zellij\n", "    - name: Zellij\n"),
		"feature":          rep("features: [plugins_from_target, web_server_capability]", "features: [\"a b\"]"),
		"campo de más":     rep("      default_features: false\n", "      default_features: false\n      profile: release\n"),
		"regen sin motivo": rep("    reason: prebuilt plugins; debian/rules builds them from default-plugins/\n", ""),
	} {
		if _, err := Parse([]byte(src), "packages/tepache-hello-go.yaml"); err == nil {
			t.Errorf("%s: el schema debería rechazarlo", name)
		}
	}
}

// TestCargoRules: debian/rules de un paquete con cargo usa cargo.mk, el
// cargo-config.toml generado y una variable por compilación.
func TestCargoRules(t *testing.T) {
	m, err := Parse([]byte(rustManifest(t)), "packages/tepache-hello-go.yaml")
	if err != nil {
		t.Fatal(err)
	}
	good := "#!/usr/bin/make -f\ninclude debian/upstream/cargo.mk\n" +
		"CARGO := cargo build --frozen --offline --config debian/upstream/cargo-config.toml\n" +
		"%:\n\tdh $@\noverride_dh_auto_build:\n\t$(CARGO) $(CARGO_BUILD_PLUGINS)\n\t$(CARGO) $(CARGO_BUILD_ZELLIJ)\n" +
		"override_dh_clean:\n\tdh_clean -Xvendor/\n"
	cases := map[string]struct{ rules, want string }{
		"bien":          {good, ""},
		"sin include":   {strings.Replace(good, "include debian/upstream/cargo.mk\n", "", 1), "debe incluir debian/upstream/cargo.mk"},
		"sin config":    {strings.Replace(good, " --config debian/upstream/cargo-config.toml", "", 1), "--config debian/upstream/cargo-config.toml"},
		"sin una build": {strings.Replace(good, "\t$(CARGO) $(CARGO_BUILD_ZELLIJ)\n", "", 1), "$(CARGO_BUILD_ZELLIJ)"},
		"sin dh_clean":  {strings.Replace(good, "\tdh_clean -Xvendor/\n", "", 1), "(falta: dh_clean -Xvendor/)"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			deb := filepath.Join(root, m.DebianDir())
			src := filepath.Join("../../testdata/fixtures/level2-go/tepache-hello-go/debian")
			if err := os.CopyFS(deb, os.DirFS(src)); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(deb, "rules"), []byte(c.rules), 0o755); err != nil {
				t.Fatal(err)
			}
			err := CheckDebianDir(root, m)
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v\nse esperaba %q", err, c.want)
			}
		})
	}
}

// TestRustFixture: el fixture del e2e (testdata/fixtures/level2-rust) pasa
// el schema, las reglas y su carpeta debian/.
func TestRustFixture(t *testing.T) {
	dir := "../../testdata/fixtures/level2-rust"
	data, err := os.ReadFile(filepath.Join(dir, "tepache-hello-rust.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := Parse(data, "packages/tepache-hello-rust.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(m, repoConfig(t), nil); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.CopyFS(filepath.Join(root, "packages"), os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	os.Chmod(filepath.Join(root, "packages/tepache-hello-rust/debian/rules"), 0o755)
	if err := CheckDebianDir(root, m); err != nil {
		t.Fatal(err)
	}
}
