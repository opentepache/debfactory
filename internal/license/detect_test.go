package license

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// TestDetectRealTexts es el spike de research.md §3 riesgo 4: licensecheck
// identifica los textos reales de los paquetes iniciales, al tag exacto, con
// cobertura suficiente.
func TestDetectRealTexts(t *testing.T) {
	cases := map[string]string{
		"fnm-v1.39.0-LICENSE":  "GPL-3.0",
		"bob-v4.3.0-LICENSE":   "MIT",
		"buf-v1.75.0-LICENSE":  "Apache-2.0",
		"aqua-v2.66.1-LICENSE": "MIT",
		"air-v1.68.0-LICENSE":  "GPL-3.0",
	}
	for file, want := range cases {
		text, err := os.ReadFile("../../testdata/licenses/" + file)
		if err != nil {
			t.Fatal(err)
		}
		d := Detect(text)
		t.Logf("%s: %v cobertura %.1f %%", file, d.IDs, d.Coverage)
		if !slices.Contains(d.IDs, want) || len(d.IDs) != 1 {
			t.Errorf("%s: detectado %v; se esperaba solo %s", file, d.IDs, want)
		}
		if d.Coverage < MinCoverage {
			t.Errorf("%s: cobertura %.1f %% < %v %%", file, d.Coverage, MinCoverage)
		}
	}
}

// TestDetectSampleNotice: el aviso de ejemplo de la GPL con los marcadores {…}
// sin rellenar no declara "o posterior"; el mismo aviso rellenado por el autor,
// sí.
func TestDetectSampleNotice(t *testing.T) {
	b, err := os.ReadFile("../../testdata/licenses/air-v1.68.0-LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	if d := Detect(b); !slices.Equal(d.IDs, []string{"GPL-3.0"}) {
		t.Errorf("aviso sin rellenar: detectado %v; se esperaba solo GPL-3.0", d.IDs)
	}
	sample := "{one line to give the program's name and a brief idea of what it does.}"
	filled := strings.Replace(string(b), sample, "Programa de ejemplo.", 1)
	if filled == string(b) {
		t.Fatal("el texto no trae el marcador del aviso")
	}
	if d := Detect([]byte(filled)); !slices.Contains(d.IDs, "GPL-3.0-or-later") {
		t.Errorf("aviso rellenado: detectado %v; falta GPL-3.0-or-later", d.IDs)
	}
}

// TestDetectVim: el LICENSE.txt de neovim (Apache-2.0 más la parte de Vim, con
// el texto actual de la licencia Vim) se identifica con cobertura suficiente.
func TestDetectVim(t *testing.T) {
	text, err := os.ReadFile("../../testdata/licenses/neovim-v0.12.7-LICENSE.txt")
	if err != nil {
		t.Fatal(err)
	}
	d := Detect(text)
	if !slices.Equal(d.IDs, []string{"Apache-2.0", "Vim"}) || d.Coverage < MinCoverage {
		t.Errorf("neovim: %v", d)
	}
}

// TestDetectUnicode3: el LICENSE de los crates de ICU4X (Unicode-3.0, con
// otros años de copyright que el texto de SPDX) se identifica.
func TestDetectUnicode3(t *testing.T) {
	text, err := os.ReadFile("../../testdata/licenses/icu_collections-2.1.1-LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	d := Detect(text)
	t.Logf("%v cobertura %.1f %%", d.IDs, d.Coverage)
	if !slices.Contains(d.IDs, "Unicode-3.0") {
		t.Errorf("detectado %v; falta Unicode-3.0", d.IDs)
	}
}
