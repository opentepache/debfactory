package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"debfactory/internal/config"
	"debfactory/internal/manifest"
	"debfactory/internal/repo"
)

// Runners estándar gratuitos de GitHub por arquitectura (constitución IX,
// specs/009). Ningún job hospedado usa runners "larger" ni de pago.
var hostedRunner = map[string]string{"amd64": "ubuntu-24.04", "arm64": "ubuntu-24.04-arm"}

// MatrixEntry es un elemento de strategy.matrix.include.
type MatrixEntry struct {
	Package string `json:"package"`
	Version string `json:"version"`
	Suite   string `json:"suite,omitempty"`
	Arch    string `json:"arch,omitempty"`
	Variant *int   `json:"variant,omitempty"`
	Runner  string `json:"runner"`
	// Suites limita l2-source a esas suites (ampliación; specs/010, D1);
	// vacío = todas las no excluidas.
	Suites []string `json:"suites,omitempty"`
	// Published: la prueba baja el .deb ya publicado (ampliación de nivel 1
	// a una suite nueva) en lugar de un artefacto l1-build (specs/010, D1).
	Published bool `json:"published,omitempty"`
}

// Matrix es la matriz de los jobs hospedados (specs/009, contracts/pipeline.md).
// Las listas vacías salen como [] para que el workflow omita el job.
type Matrix struct {
	Packages []string `json:"packages"`
	// Compare son los paquetes ya publicados que el PR reconstruye para
	// exigir el mismo sha256 (cambio de herramienta o de manifiesto sin subir
	// revision; ci compare).
	Compare  []string      `json:"compare"`
	L1Build  []MatrixEntry `json:"l1_build"`
	L2Source []MatrixEntry `json:"l2_source"`
	L2Build  []MatrixEntry `json:"l2_build"`
	Test     []MatrixEntry `json:"test"`
}

// BuildMatrix convierte un plan en la matriz: nivel 1 por arquitectura;
// nivel 2 por suite × arquitectura × variante (las dos compilaciones van en
// jobs distintos); pruebas por suite × arquitectura. Respeta exclude.suites y
// exclude.arches. Una ampliación (specs/010, D1) solo trae sus combinaciones
// nuevas: (suites nuevas × arquitecturas del paquete) ∪ (suites publicadas ×
// arquitecturas nuevas); en nivel 1, las suites nuevas de una arquitectura ya
// publicada prueban el .deb publicado (Published) y solo las arquitecturas
// nuevas se compilan.
func BuildMatrix(root string, cfg *config.Config, p *Plan) (*Matrix, error) {
	mx := &Matrix{Packages: []string{}, Compare: []string{}, L1Build: []MatrixEntry{}, L2Source: []MatrixEntry{},
		L2Build: []MatrixEntry{}, Test: []MatrixEntry{}}
	affected := append(append(append([]AffectedPackage{}, p.Publish...), p.Test...), p.Extend...)
	// Las comparaciones se compilan igual pero no se prueban (como en la
	// fase 003): solo cuenta que den el sha256 publicado.
	for _, c := range p.Compare {
		if !slices.ContainsFunc(affected, func(a AffectedPackage) bool { return a.Package == c.Package }) {
			affected = append(affected, AffectedPackage{Package: c.Package, Version: c.Version, Reason: "compare"})
		}
		mx.Compare = append(mx.Compare, c.Package)
	}
	for _, a := range affected {
		if slices.Contains(mx.Packages, a.Package) {
			continue
		}
		m, err := manifest.Validate(root, cfg, a.Package)
		if err != nil {
			return nil, err
		}
		mx.Packages = append(mx.Packages, a.Package)
		combos := Combinations(cfg, m, a)
		var srcSuites []string
		for _, c := range combos {
			runner, ok := hostedRunner[c.Arch]
			if !ok {
				return nil, fmt.Errorf("%s: no hay runner hospedado para %s", a.Package, c.Arch)
			}
			if m.Level2() {
				for v := range 2 {
					mx.L2Build = append(mx.L2Build, MatrixEntry{Package: a.Package, Version: a.Version,
						Suite: c.Suite, Arch: c.Arch, Variant: &v, Runner: runner})
				}
				if !slices.Contains(srcSuites, c.Suite) {
					srcSuites = append(srcSuites, c.Suite)
				}
			}
			if a.Reason == "compare" {
				continue
			}
			mx.Test = append(mx.Test, MatrixEntry{Package: a.Package, Version: a.Version, Suite: c.Suite, Arch: c.Arch,
				Runner: runner, Published: !m.Level2() && c.Published})
		}
		if !m.Level2() {
			// El .deb de nivel 1 sirve a todas las suites: se compila una vez
			// por arquitectura que alguna combinación no publicada necesita.
			var arches []string
			for _, c := range combos {
				if !c.Published && !slices.Contains(arches, c.Arch) {
					arches = append(arches, c.Arch)
				}
			}
			for _, arch := range arches {
				mx.L1Build = append(mx.L1Build, MatrixEntry{Package: a.Package, Version: a.Version, Arch: arch, Runner: hostedRunner[arch]})
			}
		}
		if m.Level2() && len(srcSuites) > 0 {
			e := MatrixEntry{Package: a.Package, Version: a.Version, Runner: hostedRunner["amd64"]}
			if a.Reason == Extend {
				for _, s := range cfg.Suites { // en el orden de la configuración
					if slices.Contains(srcSuites, s.Name) {
						e.Suites = append(e.Suites, s.Name)
					}
				}
			}
			mx.L2Source = append(mx.L2Source, e)
		}
	}
	return mx, nil
}

// Combo es una suite y una arquitectura de una versión. Published dice que su
// arquitectura ya está publicada (en nivel 1, el .deb ya existe).
type Combo struct {
	Suite, Arch string
	Published   bool
}

// Combinations devuelve las suites × arquitecturas que la ejecución compila o
// prueba para a, en el orden de la configuración. En una ampliación
// (data-model §1), solo las nuevas: suites nuevas × arquitecturas del paquete
// ∪ suites ya publicadas (no excluidas, configuradas) × arquitecturas nuevas,
// sin duplicados; las suites publicadas que salieron de la configuración no
// entran (specs/007).
func Combinations(cfg *config.Config, m *manifest.Manifest, a AffectedPackage) []Combo {
	var out []Combo
	for _, arch := range m.Arches(cfg.Arches) {
		newArch := slices.Contains(a.Arches, arch)
		for _, s := range cfg.Suites {
			if _, excluded := m.Exclude.Suites[s.Name]; excluded {
				continue
			}
			newSuite := slices.Contains(a.Suites, s.Name)
			if a.Reason == Extend && !newSuite && !newArch {
				continue
			}
			out = append(out, Combo{Suite: s.Name, Arch: arch, Published: a.Reason == Extend && !newArch})
		}
	}
	return out
}

// ExtendLines describe cada ampliación del plan con lo que corre en GitHub
// (contracts/pipeline.md): "ampliar: <pkg> <ver> + suite S (arches):
// N compilaciones, M pruebas". En nivel 2 cada combinación nueva son dos
// compilaciones y una prueba; en nivel 1, una compilación por arquitectura
// nueva y una prueba por combinación.
func ExtendLines(root string, cfg *config.Config, p *Plan) []string {
	var out []string
	for _, a := range p.Extend {
		m, err := manifest.Validate(root, cfg, a.Package)
		if err != nil {
			continue
		}
		combos := Combinations(cfg, m, a)
		builds := 0
		if m.Level2() {
			builds = 2 * len(combos)
		} else {
			builds = len(a.Arches)
		}
		var what []string
		if len(a.Suites) > 0 {
			what = append(what, fmt.Sprintf("suite %s (%s)", strings.Join(a.Suites, " "), strings.Join(m.Arches(cfg.Arches), " ")))
		}
		if len(a.Arches) > 0 {
			what = append(what, "arquitectura "+strings.Join(a.Arches, " "))
		}
		out = append(out, fmt.Sprintf("ampliar: %s %s + %s: %d compilaciones, %d pruebas", a.Package, a.Version,
			strings.Join(what, ", "), builds, len(combos)))
	}
	return out
}

// Matrix imprime la matriz de los jobs hospedados en JSON compacto (una línea
// por lista, "clave=valor", para $GITHUB_OUTPUT).
func (r *Runner) Matrix(ctx context.Context, o Options) error {
	var p *Plan
	switch o.Mode {
	case "", "main":
		st, err := repo.ReadState(r.Root)
		if err != nil {
			return err
		}
		head, _ := gitOut(ctx, r.Root, "rev-parse", "HEAD")
		if p, err = PlanMain(r.Root, r.Cfg, st, Reference{Source: "checkout"}, head); err != nil {
			return err
		}
	case "pr":
		if o.Base == "" {
			return &InputError{"ci matrix --mode pr necesita --base REF"}
		}
		st, err := stateAt(ctx, r.Root, o.Base)
		if err != nil {
			return err
		}
		if p, err = PlanPR(ctx, r.Root, r.Cfg, o.Base, st, r.prInput()); err != nil {
			return err
		}
	default:
		return &InputError{fmt.Sprintf("ci matrix: modo %q (main o pr)", o.Mode)}
	}
	if err := p.Err().Err(); err != nil {
		return err
	}
	mx, err := BuildMatrix(r.Root, r.Cfg, p)
	if err != nil {
		return err
	}
	lines := append(p.Rebuild.Lines(), ExtendLines(r.Root, r.Cfg, p)...)
	for _, l := range lines {
		fmt.Fprintln(r.Out.Err, l) // stdout va a $GITHUB_OUTPUT
	}
	if len(lines) > 0 {
		r.summary("### debfactory ci matrix\n\n- " + strings.Join(lines, "\n- ") + "\n")
	}
	return writeMatrix(r.Out.Out, mx)
}

func writeMatrix(w interface{ Write([]byte) (int, error) }, mx *Matrix) error {
	for _, kv := range []struct {
		k string
		v any
	}{{"packages", mx.Packages}, {"compare", mx.Compare}, {"l1_build", mx.L1Build}, {"l2_source", mx.L2Source},
		{"l2_build", mx.L2Build}, {"test", mx.Test}} {
		b, err := json.Marshal(kv.v)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "%s=%s\n", kv.k, b); err != nil {
			return err
		}
	}
	return nil
}
