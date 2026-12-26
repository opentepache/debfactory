package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"debfactory/internal/gomod"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/report"
	"debfactory/internal/supply"
)

// depsManager es un gestor de dependencias del lenguaje de nivel 2
// (specs/013, research D6): obtiene y verifica las dependencias, dice dónde
// queda cada una (para sus licencias) y qué componente del paquete fuente
// forman.
type depsManager interface {
	// Component es el nombre del componente .orig-<componente>.
	Component() string
	// Dir es el directorio del componente en el árbol del fuente, que también
	// da nombre a su tarball; se conoce tras Resolve.
	Dir() string
	// Resolve obtiene las dependencias del fuente src (ya extraído) con el
	// toolchain del host tc, usando work para lo temporal. Devuelve el árbol
	// del componente y las dependencias para el lockfile. expected son las
	// del lockfile (vacío en lock).
	Resolve(ctx context.Context, e *Env, m *manifest.Manifest, src, tc, work string, expected []lock.Dep) (string, []lock.Dep, error)
	// DepDir es el directorio de la dependencia d dentro del árbol tree.
	DepDir(tree string, d lock.Dep) string
	// BuildEnv son variables fijas para el contenedor de compilación.
	BuildEnv() []string
}

// managerFor devuelve el gestor del manifiesto (nil sin deps).
func managerFor(m *manifest.Manifest) depsManager {
	if m.Deps == nil {
		return nil
	}
	switch m.Deps.Manager {
	case "go":
		return goManager{}
	case "cargo":
		return &cargoManager{}
	}
	return zigManager{}
}

// componentSHA es el sha256 del componente del gestor en el lockfile.
func componentSHA(e *lock.Entry, comp string) string { return e.Components()[comp] }

// setComponentSHA guarda el sha256 del componente en el campo del gestor.
func setComponentSHA(e *lock.Entry, comp, sha string) {
	switch comp {
	case "vendor":
		e.VendorSHA256 = sha
	case "cargo-vendor":
		e.VendorSHA256, e.VendorDir = sha, comp
	default:
		e.ZigdepsSHA256 = sha
	}
}

// checkComponents exige que el lockfile tenga exactamente el componente del
// gestor (o ninguno si el paquete no tiene deps; research D5).
func checkComponents(m *manifest.Manifest, entry *lock.Entry) error {
	want := ""
	if mgr := managerFor(m); mgr != nil {
		want = mgr.Component()
	}
	for comp := range entry.Components() {
		if comp != want && !(comp == "cargo-vendor" && m.Deps != nil && m.Deps.Manager == "cargo") {
			manager := "ninguno"
			if m.Deps != nil {
				manager = m.Deps.Manager
			}
			if want == "" {
				want = "ninguno"
			}
			return fmt.Errorf("lockfile: tiene %s, el gestor %s usa %s (ejecuta lock)", comp, manager, want)
		}
	}
	return nil
}

// ZigFetcherFactory crea el ZigFetcher de lock y de la preparación del fuente
// (por defecto, zig fetch en un contenedor; las pruebas lo sustituyen).
type ZigFetcherFactory func(ctx context.Context, toolchain, cache string) (supply.ZigFetcher, func(), error)

func defaultZigFetcher(ctx context.Context, toolchain, cache string) (supply.ZigFetcher, func(), error) {
	f, err := supply.NewContainerZigFetcher(ctx, toolchain, cache)
	if err != nil {
		return nil, nil, err
	}
	return f, f.Close, nil
}

// GoFetcherFactory crea el GoFetcher (por defecto go mod vendor en un
// contenedor; las pruebas lo sustituyen). modcache es la caché de módulos.
type GoFetcherFactory func(ctx context.Context, toolchain, modcache string) (supply.GoFetcher, func(), error)

func defaultGoFetcher(ctx context.Context, toolchain, modcache string) (supply.GoFetcher, func(), error) {
	f, err := supply.NewContainerGoFetcher(ctx, toolchain, modcache)
	if err != nil {
		return nil, nil, err
	}
	return f, f.Close, nil
}

// zigManager son las dependencias de Zig de la fase 009 (build.zig.zon).
type zigManager struct{}

func (zigManager) Component() string                     { return "zigdeps" }
func (zigManager) Dir() string                           { return "zigdeps" }
func (zigManager) DepDir(tree string, d lock.Dep) string { return filepath.Join(tree, d.Hash) }
func (zigManager) BuildEnv() []string                    { return nil }

func (zigManager) Resolve(ctx context.Context, e *Env, m *manifest.Manifest, src, tc, work string, expected []lock.Dep) (string, []lock.Dep, error) {
	factory := e.ZigFetcher
	if factory == nil {
		factory = defaultZigFetcher
	}
	f, closeFn, err := factory(ctx, tc, filepath.Join(work, "zigcache"))
	if err != nil {
		return "", nil, err
	}
	defer closeFn()
	var store *supply.DepStore
	if e.Fetcher != nil && e.Fetcher.Cache != "" {
		store = &supply.DepStore{Dir: filepath.Join(e.Fetcher.Cache, "zigdeps")}
		if len(expected) > 0 {
			store.Expected = map[string]string{}
			for _, d := range expected {
				store.Expected[d.Hash] = d.SHA256
			}
		}
	}
	tree := filepath.Join(work, "deps")
	list, err := supply.ResolveZigDeps(ctx, src, m.Deps.ExcludePaths, m.Deps.Skip, f, tree, store)
	return tree, list, err
}

// goManager son los módulos de Go (specs/013): go mod vendor en un
// contenedor y verificación propia contra go.sum.
type goManager struct{}

func (goManager) Component() string { return "vendor" }

func (goManager) Dir() string { return "vendor" }

func (goManager) DepDir(tree string, d lock.Dep) string {
	return filepath.Join(tree, filepath.FromSlash(d.Name))
}

// BuildEnv apaga también el workspace: vendor/ corresponde a go.mod, no a un
// go.work del fuente.
func (goManager) BuildEnv() []string {
	return []string{"GOTOOLCHAIN=local", "GOPROXY=off", "GOWORK=off"}
}

func (goManager) Resolve(ctx context.Context, e *Env, m *manifest.Manifest, src, tc, work string, expected []lock.Dep) (string, []lock.Dep, error) {
	if err := checkGoVersion(m, src); err != nil {
		return "", nil, err
	}
	factory := e.GoFetcher
	if factory == nil {
		factory = defaultGoFetcher
	}
	modcache := filepath.Join(work, "gomod")
	if e.Fetcher != nil && e.Fetcher.Cache != "" {
		modcache = filepath.Join(e.Fetcher.Cache, "gomod")
	}
	f, closeFn, err := factory(ctx, tc, modcache)
	if err != nil {
		return "", nil, err
	}
	defer closeFn()
	tree := filepath.Join(work, "vendor")
	list, err := supply.ResolveGoModules(ctx, src, f, tree, modcache)
	if err != nil {
		return "", nil, fmt.Errorf("%s %s: %w", m.Name, m.Version, err)
	}
	return tree, list, nil
}

// checkGoVersion exige que la línea go del go.mod de upstream no pida más que
// el toolchain declarado (research D7).
func checkGoVersion(m *manifest.Manifest, src string) error {
	data, err := os.ReadFile(filepath.Join(src, "go.mod"))
	if err != nil {
		return fmt.Errorf("el fuente no tiene go.mod: %v", err)
	}
	need, err := gomod.GoVersion(data)
	if err != nil {
		return err
	}
	if gomod.CompareGo(need, m.Toolchain.Version) > 0 {
		return report.New(report.ToolchainVersion, fmt.Sprintf("go.mod de %s %s pide Go %s; el manifiesto declara %s (sube toolchain.version y ejecuta lock)",
			m.Name, m.Version, need, m.Toolchain.Version))
	}
	return nil
}
