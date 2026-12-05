package lint

import (
	"strings"
	"testing"

	"debfactory/internal/config"
	"debfactory/internal/testutil"
)

// TestDockerfilePatch: la imagen corrige la revisión dep5 y falla al
// construirse si la línea de lintian cambió (specs/009).
func TestDockerfilePatch(t *testing.T) {
	d := dockerfile("debian:trixie")
	for _, want := range []string{"grep -q 'my $parser = XML::LibXML->new;'",
		"XML::LibXML->new(expand_entities => 0, load_ext_dtd => 0);", dep5File} {
		if !strings.Contains(d, want) {
			t.Errorf("falta %q en\n%s", want, d)
		}
	}
}

// TestEvaluateOverrides (specs/010, FR-015): un override de una etiqueta de
// seguridad, licencia o copyright se ignora y falla; uno permitido pasa.
func TestEvaluateOverrides(t *testing.T) {
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	r := parse([]byte("W: ghostty: some-warning x\nO: ghostty: statically-linked-binary [usr/bin/ghostty]\n"))
	if len(r.Overrides) != 1 || Tag(r.Overrides[0]) != "statically-linked-binary" {
		t.Fatalf("parse = %+v", r)
	}
	if err := evaluate(cfg, r, nil, nil); err != nil {
		t.Errorf("override permitido: %v", err)
	}
	r = parse([]byte("O: ghostty source: copyright-not-using-common-license-for-gpl\n"))
	err = evaluate(cfg, r, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "copyright-not-using-common-license-for-gpl") {
		t.Errorf("override prohibido en el paquete fuente: %v", err)
	}
	if Tag("E: tepache-hello: binary-without-manpage usr/bin/x") != "binary-without-manpage" {
		t.Error("Tag de una línea E:")
	}
}

// TestEvaluateFalsePositive (constitución 1.13.0): una etiqueta de
// lintian.false_positive_tags silenciada pasa solo si el manifiesto la declara
// como falso positivo para esa misma ruta; sin declaración, en otra ruta o con
// una etiqueta fuera de la lista, sigue fallando.
func TestEvaluateFalsePositive(t *testing.T) {
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	r := parse([]byte("O: atuin: embedded-library libyaml [usr/bin/atuin]\n"))
	fp := []FalsePositive{{Tag: "embedded-library", Path: "/usr/bin/atuin"}}
	if err := evaluate(cfg, r, fp, nil); err != nil {
		t.Errorf("falso positivo declarado: %v", err)
	}
	for name, fps := range map[string][]FalsePositive{
		"sin declarar": nil,
		"otra ruta":    {{Tag: "embedded-library", Path: "/usr/bin/otro"}},
	} {
		if err := evaluate(cfg, r, fps, nil); err == nil {
			t.Errorf("%s: se esperaba error", name)
		}
	}
	r = parse([]byte("O: x: setuid-binary [usr/bin/x]\n"))
	if err := evaluate(cfg, r, []FalsePositive{{Tag: "setuid-binary", Path: "/usr/bin/x"}}, nil); err == nil {
		t.Error("una etiqueta fuera de false_positive_tags no admite la excepción")
	}
}

// TestEvaluateEmbedded (constitución 1.16.0): una biblioteca embebida declarada
// silencia embedded-library solo para esa biblioteca, en esa ruta y si la
// biblioteca está en lintian.embedded_libraries; nunca otra etiqueta.
func TestEvaluateEmbedded(t *testing.T) {
	cfg, err := config.Load(testutil.ProjectRoot())
	if err != nil {
		t.Fatal(err)
	}
	zig := []Embedded{{Library: "zlib", Path: "/usr/bin/zig"}}
	for _, tc := range []struct {
		name, line string
		es         []Embedded
		ok         bool
	}{
		{"declarada", "O: zig: embedded-library zlib [usr/bin/zig]", zig, true},
		{"sin declarar", "O: zig: embedded-library zlib [usr/bin/zig]", nil, false},
		{"otra ruta", "O: zig: embedded-library zlib [usr/bin/zig-otro]", zig, false},
		{"otra biblioteca", "O: zig: embedded-library libpng [usr/bin/zig]", zig, false},
		{"fuera de la config", "O: zig: embedded-library libyaml [usr/bin/zig]",
			[]Embedded{{Library: "libyaml", Path: "/usr/bin/zig"}}, false},
		{"otra etiqueta", "O: zig: setuid-binary [usr/bin/zig]", zig, false},
	} {
		err := evaluate(cfg, parse([]byte(tc.line+"\n")), nil, tc.es)
		if (err == nil) != tc.ok {
			t.Errorf("%s: error = %v", tc.name, err)
		}
	}
}
