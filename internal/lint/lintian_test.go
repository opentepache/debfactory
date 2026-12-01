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
	if err := evaluate(cfg, r); err != nil {
		t.Errorf("override permitido: %v", err)
	}
	r = parse([]byte("O: ghostty source: copyright-not-using-common-license-for-gpl\n"))
	err = evaluate(cfg, r)
	if err == nil || !strings.Contains(err.Error(), "copyright-not-using-common-license-for-gpl") {
		t.Errorf("override prohibido en el paquete fuente: %v", err)
	}
	if Tag("E: tepache-hello: binary-without-manpage usr/bin/x") != "binary-without-manpage" {
		t.Error("Tag de una línea E:")
	}
}
