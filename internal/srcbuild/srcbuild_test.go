package srcbuild

import (
	"slices"
	"strings"
	"testing"
)

// TestScriptRegenerated (specs/014, research D9): las rutas regeneradas se
// borran tras dpkg-source -x y antes de dpkg-buildpackage, pasadas como
// argumentos; sin rutas, el script es el de siempre.
func TestScriptRegenerated(t *testing.T) {
	spec := Spec{Source: &Source{DSC: "p_1.dsc"}, Tree: "p-1"}
	if got := script(spec, "022"); got[2] != buildScript || len(got) != 7 {
		t.Errorf("sin rutas: %q", got)
	}
	spec.Regenerated = []string{"assets/plugins", "a b.wasm"}
	got := script(spec, "022")
	if got[2] != regenScript || !slices.Equal(got[7:], spec.Regenerated) {
		t.Fatalf("con rutas: %q", got)
	}
	x := strings.Index(regenScript, "dpkg-source -x")
	rm := strings.Index(regenScript, `rm -rf -- "$p"`)
	b := strings.Index(regenScript, "dpkg-buildpackage")
	if x < 0 || rm < x || b < rm || strings.Contains(regenScript, "assets") {
		t.Errorf("orden del script:\n%s", regenScript)
	}
}
