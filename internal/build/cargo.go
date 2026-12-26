package build

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"debfactory/internal/cargolock"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/report"
	"debfactory/internal/supply"
)

// CargoFetcherFactory crea el CargoFetcher (por defecto cargo y git en un
// contenedor; las pruebas lo sustituyen). cache es el CARGO_HOME.
type CargoFetcherFactory func(ctx context.Context, toolchain, cache string) (supply.CargoFetcher, func(), error)

func defaultCargoFetcher(ctx context.Context, toolchain, cache string) (supply.CargoFetcher, func(), error) {
	f, err := supply.NewContainerCargoFetcher(ctx, toolchain, cache)
	if err != nil {
		return nil, nil, err
	}
	return f, f.Close, nil
}

// cargoManager son los crates de Rust (specs/014): cargo vendor en un
// contenedor y verificación propia contra Cargo.lock y los commits de git.
// Guarda el resultado de Resolve: DepDir y los archivos del paquete fuente
// lo usan.
type cargoManager struct {
	res *supply.CargoResult
}

func (*cargoManager) Component() string { return "vendor" }

// Dir es cargo-vendor si el fuente ya usa vendor/ (specs/017, D1).
func (c *cargoManager) Dir() string { return c.res.Dir }

func (c *cargoManager) DepDir(tree string, d lock.Dep) string {
	return filepath.Join(tree, c.res.Dirs[d.Name+" "+d.Version])
}

func (*cargoManager) BuildEnv() []string { return []string{"CARGO_NET_OFFLINE=true"} }

func (c *cargoManager) Resolve(ctx context.Context, e *Env, m *manifest.Manifest, src, tc, work string, _ []lock.Dep) (string, []lock.Dep, error) {
	if err := checkRustVersion(m, src); err != nil {
		return "", nil, err
	}
	factory := e.CargoFetcher
	if factory == nil {
		factory = defaultCargoFetcher
	}
	cache := filepath.Join(work, "cargo-home")
	if e.Fetcher != nil && e.Fetcher.Cache != "" {
		cache = filepath.Join(e.Fetcher.Cache, "cargo")
	}
	f, closeFn, err := factory(ctx, tc, cache)
	if err != nil {
		return "", nil, err
	}
	defer closeFn()
	tree := filepath.Join(work, "vendor")
	res, err := supply.ResolveCargoCrates(ctx, src, f, tree, filepath.Join(work, "cargo-git"), supply.CargoOptions{
		Label: m.Name + " " + m.Version, Builds: m.CargoBuilds(), Remove: m.Deps.Remove, Regenerated: m.Regenerated})
	if err != nil {
		return "", nil, err
	}
	c.res = res
	return tree, res.Deps, nil
}

// checkRustVersion exige que el rust-version del Cargo.toml de upstream no
// pida más que el toolchain declarado (research D7). rust-toolchain.toml se
// ignora: manda el manifiesto.
func checkRustVersion(m *manifest.Manifest, src string) error {
	data, err := os.ReadFile(filepath.Join(src, "Cargo.toml"))
	if err != nil {
		return fmt.Errorf("el fuente no tiene Cargo.toml: %v", err)
	}
	need, err := cargolock.RustVersion(data)
	if err != nil {
		return err
	}
	if need != "" && cargolock.CompareRust(need, m.Toolchain.Version) > 0 {
		return report.New(report.ToolchainVersion, fmt.Sprintf("Cargo.toml de %s %s pide Rust %s; el manifiesto declara %s (sube toolchain.version y ejecuta lock)",
			m.Name, m.Version, need, m.Toolchain.Version))
	}
	return nil
}

// upstreamFiles son los archivos que la herramienta escribe en
// debian/upstream/ (research D5): cargo.mk, con los argumentos de cada
// compilación, y cargo-config.toml, con la sustitución de fuentes por el
// componente vendor.
func (c *cargoManager) upstreamFiles(m *manifest.Manifest) map[string][]byte {
	return map[string][]byte{
		"cargo.mk":          []byte(cargoMk(m)),
		"cargo-config.toml": []byte("# Generado por debfactory (specs/014): los crates salen del componente " + c.res.Dir + ".\n" + c.res.Replacement),
	}
}

// cargoMk es debian/upstream/cargo.mk: una variable por compilación, en orden.
func cargoMk(m *manifest.Manifest) string {
	vars := map[string]string{}
	for _, b := range m.CargoBuilds() {
		vars[cargolock.MakeVar(b.Name)] = strings.Join(b.Args(), " ")
	}
	var sb strings.Builder
	sb.WriteString("# Generado por debfactory (specs/014): argumentos de cargo de cada compilación\n# declarada en deps.builds.\n")
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		fmt.Fprintf(&sb, "%s := %s\n", k, vars[k])
	}
	return sb.String()
}

// regeneratedPaths son las rutas de regenerated sin la / final (research D9).
func regeneratedPaths(m *manifest.Manifest) []string {
	var out []string
	for _, r := range m.Regenerated {
		out = append(out, strings.TrimSuffix(r.Path, "/"))
	}
	return out
}

// cargoLockSummary imprime el resumen de lock de un paquete en Rust
// (contracts/level2-rust.md §3).
func (e *Env) cargoLockSummary(m *manifest.Manifest, entry *lock.Entry, res *supply.CargoResult, licenses map[string][]string) {
	sig := "sin firma"
	if s := m.Toolchain.Signing; s != nil {
		sig = "firma " + s.Kind() + " ok"
	}
	var tcs []string
	for _, a := range slices.Sorted(maps.Keys(entry.Toolchain)) {
		tcs = append(tcs, fmt.Sprintf("%s %s (%s)", a, entry.Toolchain[a], sig))
	}
	e.Out.Line("toolchain rust %s: %s", m.Toolchain.Version, strings.Join(tcs, ", "))
	if len(entry.ToolchainComponents) > 0 {
		var cs []string
		for _, u := range slices.Sorted(maps.Keys(entry.ToolchainComponents)) {
			cs = append(cs, fmt.Sprintf("%s %s (%s)", strings.TrimSuffix(filepath.Base(u), ".tar.xz"), entry.ToolchainComponents[u], sig))
		}
		e.Out.Line("componentes del toolchain: %s", strings.Join(cs, ", "))
	}
	n := len(entry.Deps)
	e.Out.Line("crates: %d verificados contra Cargo.lock (%d de crates.io, %d de git), %d fuera del cierre como stubs (vendor %s)",
		n, n-res.Git, res.Git, res.Stubs, entry.VendorSHA256)
	for _, d := range entry.Deps {
		if strings.HasPrefix(d.Hash, "git:") {
			e.Out.Line("  git %s %s: %s", d.Name, d.Version, d.URL)
		}
	}
	var bs []string
	for _, b := range m.CargoBuilds() {
		where := "linux"
		if len(b.Targets) > 0 {
			where = strings.Join(b.Targets, ", ")
		}
		desc := fmt.Sprintf("%s (%s", b.Name, where)
		switch n := len(b.Packages); n {
		case 0:
		case 1:
			desc += ", 1 paquete"
		default:
			desc += fmt.Sprintf(", %d paquetes", n)
		}
		if !b.DefaultFeatures {
			desc += ", sin features por defecto"
		}
		bs = append(bs, desc+")")
	}
	e.Out.Line("compilaciones: %s", strings.Join(bs, ", "))
	if len(m.Deps.Remove) > 0 {
		e.Out.Line("quitados de los crates (deps.remove): %d archivos en %d rutas", res.Removed, len(m.Deps.Remove))
	}
	if len(m.Regenerated) > 0 {
		e.Out.Line("regenerados del fuente (regenerated): %d archivos en %d rutas", res.Regenerated, len(m.Regenerated))
	}
	e.Out.Line("licencias de los crates:")
	for _, id := range slices.Sorted(maps.Keys(licenses)) {
		e.Out.Line("  %s: %s", id, strings.Join(licenses[id], ", "))
	}
}
