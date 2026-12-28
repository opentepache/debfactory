package ci

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Reglas de los workflows de `packages` (specs/009, contracts/pipeline.md,
// constitución IX): los jobs en runners hospedados no reciben secretos ni
// escritura del repositorio; solo un job (publish, en la PC) usa runner propio
// y nunca en el workflow de PR; todas las acciones van fijadas por sha.

// hostedRunners son las etiquetas permitidas en runners hospedados: los
// estándar gratuitos, o la que elige `ci matrix` (que solo emite esas).
var hostedRunners = []string{"ubuntu-24.04", "ubuntu-24.04-arm", "${{ matrix.runner }}"}

// hostedPermissions son los permisos que un job hospedado puede declarar.
var hostedPermissions = map[string]string{
	"contents":      "read",
	"id-token":      "write", // atestación
	"attestations":  "write", // atestación
	"pull-requests": "write", // comentario del PR
}

var pinnedAction = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}$`)

type wfJob struct {
	RunsOn      any              `yaml:"runs-on"`
	Permissions any              `yaml:"permissions"`
	Steps       []map[string]any `yaml:"steps"`
	Uses        string           `yaml:"uses"`
}

type workflow struct {
	Name string           `yaml:"name"`
	Jobs map[string]wfJob `yaml:"jobs"`
	raw  map[string]any
}

// LintWorkflow revisa un workflow y devuelve los problemas encontrados.
func LintWorkflow(name string, data []byte) []string {
	var wf workflow
	if err := yaml.Unmarshal(data, &wf); err != nil {
		return []string{fmt.Sprintf("%s: YAML inválido: %v", name, err)}
	}
	var rawJobs struct {
		Jobs map[string]any `yaml:"jobs"`
	}
	yaml.Unmarshal(data, &rawJobs)
	var out []string
	add := func(job, format string, args ...any) {
		out = append(out, fmt.Sprintf("%s: job %s: %s", name, job, fmt.Sprintf(format, args...)))
	}
	jobs := make([]string, 0, len(wf.Jobs))
	for j := range wf.Jobs {
		jobs = append(jobs, j)
	}
	sort.Strings(jobs)
	var selfHosted []string
	for _, j := range jobs {
		job := wf.Jobs[j]
		labels := runsOn(job.RunsOn)
		if job.Uses != "" && !pinnedAction.MatchString(job.Uses) && !strings.HasPrefix(job.Uses, "./") {
			add(j, "workflow reutilizable sin fijar por sha: %s", job.Uses)
		}
		for _, st := range job.Steps {
			if u, _ := st["uses"].(string); u != "" && !pinnedAction.MatchString(u) && !strings.HasPrefix(u, "./") {
				add(j, "acción sin fijar por sha de 40 caracteres: %s", u)
			}
		}
		if slices.Contains(labels, "self-hosted") {
			selfHosted = append(selfHosted, j)
			if j != "publish" || !slices.Equal(labels, []string{"self-hosted", "debfactory-main"}) {
				add(j, "runner propio %v: solo el job publish en [self-hosted, debfactory-main]", labels)
			}
			for _, st := range job.Steps {
				if u, _ := st["uses"].(string); strings.HasPrefix(u, "actions/download-artifact@") {
					add(j, "actions/download-artifact baja todo a la vez y sin reintentos: usa debfactory ci artifacts")
				}
			}
			continue
		}
		if len(labels) != 1 || !slices.Contains(hostedRunners, labels[0]) {
			add(j, "runner %v: solo runners estándar (%s)", labels, strings.Join(hostedRunners, ", "))
		}
		perms, ok := job.Permissions.(map[string]any)
		if !ok {
			add(j, "un job hospedado MUST declarar sus permisos (mapa, aunque sea {})")
		}
		for k, v := range perms {
			if want, ok := hostedPermissions[k]; !ok || fmt.Sprint(v) != want {
				add(j, "permiso %s: %v no está permitido en un runner hospedado", k, v)
			}
		}
		if b, err := yaml.Marshal(rawJobs.Jobs[j]); err == nil && strings.Contains(string(b), "secrets.") {
			add(j, "un job hospedado no puede usar secrets.*")
		}
		for _, st := range job.Steps {
			if run, _ := st["run"].(string); strings.Contains(run, "github.event.pull_request.labels") {
				add(j, "las etiquetas del PR MUST pasar por env (PR_LABELS), nunca interpoladas en run:")
			}
		}
	}
	out = append(out, matrixContract(name, rawJobs.Jobs)...)
	out = append(out, toolContract(name, rawJobs.Jobs)...)
	if len(selfHosted) > 1 {
		out = append(out, fmt.Sprintf("%s: más de un job en runner propio: %v", name, selfHosted))
	}
	if wf.Name == "pr" && len(selfHosted) > 0 {
		out = append(out, fmt.Sprintf("%s: el workflow de PR no puede usar runners propios (%v)", name, selfHosted))
	}
	return out
}

// runsOn normaliza runs-on (cadena o lista) a una lista de etiquetas.
func runsOn(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
		return out
	}
	return nil
}

// toolVerify son las condiciones con las que un job verifica el binario de
// debfactory que baja: lo publicó el workflow tool.yml de debfactory, en main,
// desde el commit exacto de debfactory.version y en un runner de GitHub.
var toolVerify = []string{
	"gh attestation verify",
	"--repo opentepache/debfactory",
	"--signer-workflow opentepache/debfactory/.github/workflows/tool.yml",
	`--source-digest "$TOOL_SHA"`,
	"--source-ref refs/heads/main",
	"--deny-self-hosted-runners",
}

// toolContract: ningún job compila debfactory (cada compilación baja el
// toolchain y los módulos de Go otra vez); el que usa la versión de
// debfactory.version baja el binario publicado y verifica su atestación.
func toolContract(name string, jobs map[string]any) []string {
	var out []string
	names := make([]string, 0, len(jobs))
	for j := range jobs {
		names = append(names, j)
	}
	sort.Strings(names)
	for _, j := range names {
		b, err := yaml.Marshal(jobs[j])
		if err != nil {
			continue
		}
		text := string(b)
		if strings.Contains(text, "go build") || strings.Contains(text, "actions/setup-go@") {
			out = append(out, fmt.Sprintf("%s: job %s: debfactory no se compila en los jobs: se baja el release tool-<sha> y se verifica", name, j))
		}
		if !strings.Contains(text, "debfactory.version") {
			continue
		}
		for _, want := range toolVerify {
			if !strings.Contains(text, want) {
				out = append(out, fmt.Sprintf("%s: job %s: el binario de debfactory MUST verificarse con %s", name, j, want))
			}
		}
	}
	return out
}

// matrixContract comprueba que los jobs de la matriz usen los campos que emite
// `ci matrix` (specs/010, D1): el job que corre `debfactory test` respeta
// matrix.published (--published, sin bajar artefactos) y el que corre
// `debfactory level2 source` pasa matrix.suites (--suites).
func matrixContract(name string, jobs map[string]any) []string {
	var out []string
	names := make([]string, 0, len(jobs))
	for j := range jobs {
		names = append(names, j)
	}
	sort.Strings(names)
	for _, j := range names {
		b, err := yaml.Marshal(jobs[j])
		if err != nil {
			continue
		}
		text := string(b)
		if strings.Contains(text, "debfactory test ") && strings.Contains(text, "matrix.") &&
			(!strings.Contains(text, "matrix.published") || !strings.Contains(text, "--published")) {
			out = append(out, fmt.Sprintf("%s: job %s: debfactory test MUST respetar matrix.published (--published)", name, j))
		}
		if strings.Contains(text, "debfactory level2 source") &&
			(!strings.Contains(text, "matrix.suites") || !strings.Contains(text, "--suites")) {
			out = append(out, fmt.Sprintf("%s: job %s: level2 source MUST pasar matrix.suites (--suites)", name, j))
		}
	}
	return out
}
