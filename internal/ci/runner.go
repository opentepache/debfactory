package ci

import (
	"context"

	"debfactory/internal/build"
	"debfactory/internal/config"
	"debfactory/internal/container"
	"debfactory/internal/fetch"
	"debfactory/internal/forge"
	"debfactory/internal/repo"
	"debfactory/internal/report"
)

// Options son las opciones de las órdenes ci (contracts/cli.md).
type Options struct {
	Mode, Base, Package, Version, Reason string
	Stage, StageFile, Against            string
	Last, Fix                            bool
	Jobs                                 int
	// Force y DryRun son de ci watch (specs/005-upstream-release-watch).
	Force, DryRun bool
	// Artifacts: ci main acepta los artefactos de los jobs hospedados de
	// ese directorio en lugar de construir y probar en la PC (specs/009).
	Artifacts string
	// Local: ci main construye y prueba todo en la PC (FR-011b).
	Local bool
}

// Runner reúne lo que necesitan las órdenes ci.
type Runner struct {
	Root    string // raíz del repositorio git (el checkout)
	Cfg     *config.Config
	Env     *Env
	Out     *report.Printer
	Repo    *repo.Env
	Build   func() *build.Env
	Cache   string
	Workdir string

	// Notifier recibe fallos y resoluciones; nil = issues de GitHub en las
	// órdenes pub (notify.go).
	Notifier Notifier

	// Codeberg consulta los tags de los upstream con forge: codeberg en el
	// detector de versiones (nil = la API pública de codeberg.org).
	Codeberg *fetch.Codeberg

	// Gates sustituye los gates 1–6 en las pruebas de internal/ci (que no
	// usan Docker): deja en root/dist los .deb y sus informes y devuelve el
	// sha256 por arquitectura. nil = build e installtest reales.
	Gates func(ctx context.Context, root, name string) (map[string]string, error)

	// accept, si no es nil, sustituye los gates por la verificación de los
	// artefactos de los jobs hospedados (ci main --artifacts).
	accept *Accept
	// AcceptHooks permite a las pruebas sustituir la atestación y la prueba
	// de humo de accept.
	AcceptHooks *Accept
	// Retry sustituye la política de reintentos del job publish en las
	// pruebas (nil = forge.DefaultRetry).
	Retry *forge.Retry

	// ToolRepoDir, si no está vacío, es el repositorio de la herramienta para
	// la decisión de reconstrucción en main en lugar del clon parcial de
	// <data>/tool.git (pruebas; specs/010, D6).
	ToolRepoDir string
}

// preflight comprueba Docker y binfmt, salvo con gates de prueba.
func (r *Runner) preflight(ctx context.Context) error {
	if r.Gates != nil {
		return nil
	}
	if r.accept != nil {
		// accept solo usa contenedores amd64 (lintian, nivel 1 y humo).
		return container.Preflight(ctx, []string{"amd64"})
	}
	return container.Preflight(ctx, r.Cfg.Arches)
}
