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

// Motivos de la decisión de reconstrucción (specs/012, data-model §1), de
// mayor a menor precedencia. Solo la etiqueta compara todo lo publicado.
const (
	ReasonLabelsUnreadable = "label-unreadable"
	ReasonLabel            = "label"
	ReasonNone             = "none"
)

// RebuildDecision es la decisión de reconstrucción de un plan (specs/012,
// data-model §1): si se compara todo lo publicado (solo con la etiqueta
// rebuild-all o si no se pudo leer) y qué cambió sin comprobarse, para los
// avisos del informe.
type RebuildDecision struct {
	From             string   `json:"from,omitempty"`              // herramienta anterior (debfactory.version)
	To               string   `json:"to,omitempty"`                // herramienta nueva
	Paths            []string `json:"paths,omitempty"`             // archivos cambiados del conjunto de construcción (aviso)
	Config           []string `json:"config,omitempty"`            // otros ci.code_paths cambiados (aviso)
	Policy           []string `json:"policy,omitempty"`            // claves de política de contenido cambiadas (aviso)
	Label            bool     `json:"label,omitempty"`             // rebuild-all
	LabelsUnreadable bool     `json:"labels_unreadable,omitempty"` // no se pudieron leer las etiquetas
	All              bool     `json:"all"`                         // comparar todo lo publicado
	Reason           string   `json:"reason"`
	Detail           string   `json:"detail,omitempty"`       // por qué no se pudo comparar la herramienta
	LabelDetail      string   `json:"label_detail,omitempty"` // por qué no se pudieron leer las etiquetas
}

// RebuildInput es lo que Decide necesita.
type RebuildInput struct {
	ToolGit    string // repositorio de la herramienta (para git diff from..to)
	From, To   string // versiones de la herramienta; vacías o iguales: no cambió
	ToolDetail string // ya se sabe que no se puede comparar la herramienta: por qué
	Config     []string
	Policy     []string
	Label      bool
	// LabelDetail no vacío: no se pudieron leer las etiquetas (falla segura).
	LabelDetail string
}

// Decide toma la decisión de reconstrucción (specs/012, research D1–D3):
// solo la etiqueta rebuild-all, o no poder leer las etiquetas, compara todo.
// Además compara las dos versiones de la herramienta en ToolGit (git diff
// --name-only from..to) contra el build-paths.txt de la versión nueva, solo
// para avisar; si no se puede, lo deja en Detail sin forzar nada.
func Decide(ctx context.Context, in RebuildInput) RebuildDecision {
	r := RebuildDecision{From: in.From, To: in.To, Config: in.Config, Policy: in.Policy, Label: in.Label,
		LabelsUnreadable: in.LabelDetail != "", LabelDetail: in.LabelDetail, Detail: in.ToolDetail}
	if r.Detail == "" && in.From != "" && in.To != "" && in.From != in.To {
		paths, err := buildPathsDiff(ctx, in.ToolGit, in.From, in.To)
		if err != nil {
			r.Detail = err.Error()
		}
		r.Paths = paths
	}
	switch {
	case r.LabelsUnreadable:
		r.Reason = ReasonLabelsUnreadable
	case r.Label:
		r.Reason = ReasonLabel
	default:
		r.Reason = ReasonNone
	}
	r.All = r.Label || r.LabelsUnreadable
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

// Lines son las líneas del informe (specs/012, contracts/pipeline.md): una
// línea "reconstrucción:" con la decisión y una "aviso:" por cada cosa que
// cambió sin comprobarse, en orden herramienta → configuración → política.
// Cuando se compara todo, los avisos van sin la coletilla de acción.
func (r *RebuildDecision) Lines() []string {
	if r == nil {
		return nil
	}
	act := func(s string) string {
		if r.All {
			return ""
		}
		return s
	}
	rng := fmt.Sprintf("herramienta %s..%s", short(r.From), short(r.To))
	var warn []string
	switch {
	case r.Detail != "" && (r.From != "" || r.To != ""):
		warn = append(warn, fmt.Sprintf("aviso: no se pudo comparar %s (%s)%s", rng, r.Detail,
			act("; pon rebuild-all si el cambio puede alterar los paquetes")))
	case r.Detail != "":
		warn = append(warn, fmt.Sprintf("aviso: no se pudo calcular qué cambió (%s)%s", r.Detail,
			act("; pon rebuild-all si el cambio puede alterar los paquetes")))
	case len(r.Paths) > 0:
		more := ""
		if len(r.Paths) > 1 {
			more = fmt.Sprintf(" (+%d)", len(r.Paths)-1)
		}
		warn = append(warn, fmt.Sprintf("aviso: %s cambia %s%s%s", rng, r.Paths[0], more,
			act(" sin comprobar lo publicado; pon rebuild-all para comprobarlo")))
	case r.From != "" && r.To != "" && r.From != r.To:
		warn = append(warn, fmt.Sprintf("aviso: %s, sin cambios de construcción", rng))
	}
	if len(r.Config) > 0 {
		warn = append(warn, fmt.Sprintf("aviso: cambia %s%s", strings.Join(r.Config, " "),
			act(" sin comprobar lo publicado; se validaron todos los manifiestos")))
	}
	if len(r.Policy) > 0 {
		warn = append(warn, fmt.Sprintf("aviso: cambia la política de contenido (%s)%s", strings.Join(r.Policy, ", "),
			act("; se recomienda rebuild-all: solo una construcción revela si lo publicado la sigue cumpliendo")))
	}
	var out []string
	switch {
	case r.LabelsUnreadable:
		out = append(out, fmt.Sprintf("reconstrucción: no se pudieron leer las etiquetas (%s) → comparar todo (falla segura)", r.LabelDetail))
	case r.Label:
		out = append(out, "reconstrucción: etiqueta rebuild-all → comparar todo")
	case len(warn) > 0:
		out = append(out, "reconstrucción: solo los paquetes cambiados; lo publicado no se compara")
	}
	return append(out, warn...)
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
