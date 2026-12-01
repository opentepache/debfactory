package ci

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"debfactory"
	"debfactory/internal/version"
)

// Motivos de la decisión de reconstrucción (data-model §2), de mayor a menor
// precedencia.
const (
	ReasonDiffUnavailable = "diff-unavailable"
	ReasonBuildPaths      = "build-paths"
	ReasonConfig          = "config"
	ReasonLabel           = "label"
	ReasonNone            = "none"
)

// RebuildDecision es la decisión de reconstrucción de un plan (specs/010,
// data-model §2): si un cambio de la herramienta o de la configuración
// obliga a reconstruir y comparar todo lo publicado.
type RebuildDecision struct {
	From   string   `json:"from,omitempty"`   // herramienta anterior (debfactory.version)
	To     string   `json:"to,omitempty"`     // herramienta nueva
	Paths  []string `json:"paths,omitempty"`  // archivos cambiados del conjunto de construcción
	Config []string `json:"config,omitempty"` // otros ci.code_paths cambiados
	Label  bool     `json:"label,omitempty"`  // rebuild-all
	All    bool     `json:"all"`              // reconstruir y comparar todo
	Reason string   `json:"reason"`
	Detail string   `json:"detail,omitempty"` // por qué no se pudo comparar
}

// Decide toma la decisión de reconstrucción (research D3–D6): compara las
// dos versiones de la herramienta en toolGit (git diff --name-only from..to)
// contra el build-paths.txt de la versión nueva. Si la diferencia o la lista
// no se pueden leer, reconstruye todo (falla segura). Sin cambio de
// herramienta (from o to vacíos, o iguales) solo cuentan config y label.
func Decide(ctx context.Context, toolGit, from, to string, configChanged []string, label bool) RebuildDecision {
	r := RebuildDecision{From: from, To: to, Config: configChanged, Label: label}
	if from != "" && to != "" && from != to {
		paths, err := buildPathsDiff(ctx, toolGit, from, to)
		if err != nil {
			r.Reason, r.Detail = ReasonDiffUnavailable, err.Error()
		}
		r.Paths = paths
	}
	switch {
	case r.Reason == ReasonDiffUnavailable:
	case len(r.Paths) > 0:
		r.Reason = ReasonBuildPaths
	case len(r.Config) > 0:
		r.Reason = ReasonConfig
	case r.Label:
		r.Reason = ReasonLabel
	default:
		r.Reason = ReasonNone
	}
	r.All = r.Label || len(r.Config) > 0 || len(r.Paths) > 0 || r.Reason == ReasonDiffUnavailable
	return r
}

// buildPathsDiff devuelve los archivos cambiados entre from y to que están en
// el conjunto de construcción de to.
func buildPathsDiff(ctx context.Context, toolGit, from, to string) ([]string, error) {
	if toolGit == "" {
		return nil, fmt.Errorf("no hay repositorio de la herramienta")
	}
	out, err := gitOut(ctx, toolGit, "diff", "--name-only", from+".."+to)
	if err != nil {
		return nil, err
	}
	list, err := gitOut(ctx, toolGit, "show", to+":build-paths.txt")
	if err != nil {
		// El binario que decide puede no ser to (la PC); su copia embebida
		// solo vale si lo es.
		self := version.Commit != "" && (strings.HasPrefix(version.Commit, to) || strings.HasPrefix(to, version.Commit))
		if !self {
			return nil, fmt.Errorf("no se pudo leer build-paths.txt de %s: %v", short(to), err)
		}
		list = string(debfactory.BuildPaths)
	}
	set := ParseBuildPaths([]byte(list))
	var paths []string
	for _, f := range strings.Fields(out) {
		if set.Match(f) {
			paths = append(paths, f)
		}
	}
	return paths, nil
}

// BuildPaths es un conjunto de construcción leído de build-paths.txt.
type BuildPaths struct{ prefixes, exact []string }

// ParseBuildPaths lee build-paths.txt: una entrada por línea, # comenta, y
// una entrada que termina en / es un prefijo.
func ParseBuildPaths(b []byte) BuildPaths {
	var s BuildPaths
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		l, _, _ := strings.Cut(sc.Text(), "#")
		l = strings.TrimSpace(l)
		switch {
		case l == "":
		case strings.HasSuffix(l, "/"):
			s.prefixes = append(s.prefixes, l)
		default:
			s.exact = append(s.exact, l)
		}
	}
	return s
}

// Match dice si un archivo del repositorio de la herramienta está en el
// conjunto.
func (s BuildPaths) Match(path string) bool {
	if slices.Contains(s.exact, path) {
		return true
	}
	for _, p := range s.prefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// Lines son las líneas "reconstrucción: …" del informe (contracts/pipeline.md):
// una por causa presente, en orden de precedencia, o la de "solo validar".
func (r *RebuildDecision) Lines() []string {
	if r == nil {
		return nil
	}
	rng := fmt.Sprintf("herramienta %s..%s", short(r.From), short(r.To))
	var out []string
	if r.Reason == ReasonDiffUnavailable {
		out = append(out, fmt.Sprintf("reconstrucción: no se pudo comparar %s..%s (%s) → comparar todo", short(r.From), short(r.To), r.Detail))
	}
	if len(r.Paths) > 0 {
		more := ""
		if len(r.Paths) > 1 {
			more = fmt.Sprintf(" (+%d)", len(r.Paths)-1)
		}
		out = append(out, fmt.Sprintf("reconstrucción: %s, cambia %s%s → comparar todo", rng, r.Paths[0], more))
	}
	if len(r.Config) > 0 {
		out = append(out, fmt.Sprintf("reconstrucción: cambia %s → comparar todo", strings.Join(r.Config, " ")))
	}
	if r.Label {
		out = append(out, "reconstrucción: etiqueta rebuild-all → comparar todo")
	}
	if len(out) == 0 && r.From != "" && r.To != "" && r.From != r.To {
		out = append(out, fmt.Sprintf("reconstrucción: %s, sin cambios de construcción → solo validar", rng))
	}
	return out
}

// ToolClone mantiene en <data>/tool.git un clon parcial y sin árbol de
// trabajo del repositorio público de la herramienta (research D6): la PC
// decide por su cuenta qué cambió entre dos versiones. Lo crea la primera vez
// y lo actualiza con fetch después; devuelve su ruta.
func ToolClone(ctx context.Context, dataDir, repository string) (string, error) {
	if repository == "" {
		return "", fmt.Errorf("ci.tool_repository no está configurado")
	}
	dir := filepath.Join(dataDir, "tool.git")
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		url := "https://github.com/" + repository + ".git"
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			return "", err
		}
		if _, err := gitOut(ctx, dataDir, "clone", "-q", "--bare", "--filter=blob:none", url, dir); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
		return dir, nil
	}
	if _, err := gitOut(ctx, dir, "fetch", "-q", "--filter=blob:none", "origin", "+refs/heads/*:refs/heads/*"); err != nil {
		return "", err
	}
	return dir, nil
}
