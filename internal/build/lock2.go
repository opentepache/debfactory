package build

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"debfactory/internal/fetch"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/report"
	"debfactory/internal/srcbuild"
	"debfactory/internal/srcpkg"
	"debfactory/internal/supply"
)

// forManifest devuelve el Env con el fetcher que admite los orígenes extra
// del manifiesto (sitio de releases de upstream, toolchain; specs/009).
func (e *Env) forManifest(m *manifest.Manifest) *Env {
	hosts := m.ExtraHosts()
	if len(hosts) == 0 {
		return e
	}
	c := *e
	c.Fetcher = e.Fetcher.WithHosts(hosts...)
	return &c
}

// TagArchiveURL es el archivo del tag de git que genera GitHub.
func TagArchiveURL(m *manifest.Manifest) string {
	tag, _ := m.RenderedTag()
	return "https://github.com/" + m.Upstream + "/archive/refs/tags/" + tag + ".tar.gz"
}

// lockLevel2 completa la entrada de un paquete de nivel 2 (specs/009): el
// tarball contra el tag de git (FR-014), el toolchain de cada arquitectura
// (FR-001) y las dependencias del lenguaje (FR-002, FR-003) con su
// componente determinista (research D3).
func (e *Env) lockLevel2(ctx context.Context, m *manifest.Manifest, entry *lock.Entry, source string,
	get func(url, arch string) (download, error)) error {
	fail := func(stage report.Stage, err error) error { return report.Wrap(err, stage, m.Name, m.Version, "") }
	// Tarball de release contra el tag (no aplica si el fuente es el propio
	// archivo del tag).
	if tagURL := TagArchiveURL(m); mustRender(m, m.Source.URL) != tagURL {
		d, err := get(tagURL, "")
		if err != nil {
			return err
		}
		diff, err := supply.CompareTag(source, m.Source.Format, d.path)
		if err != nil {
			return fail(report.TagDiff, err)
		}
		var declared []string
		for _, x := range m.Source.ExtraFiles {
			declared = append(declared, x.Path)
		}
		if entry.ExtraFiles, err = diff.CheckExtras(declared, nil); err != nil {
			return fail(report.TagDiff, err)
		}
		if len(entry.ExtraFiles) == 0 {
			entry.ExtraFiles = nil
		}
		entry.TagArchiveSHA256 = d.sha
	}
	if m.Toolchain == nil {
		return nil
	}
	v := &supply.Verifier{Root: e.Root, Pkg: m.Name, Sigstore: e.Sigstore}
	entry.Toolchain = map[string]string{}
	var hostTarball string
	for _, arch := range m.Arches(e.Cfg.Arches) {
		r, err := supply.FetchToolchain(ctx, e.Fetcher, v, m.Toolchain, arch, "", "")
		if err != nil {
			return fail(report.Toolchain, err)
		}
		entry.Toolchain[arch] = r.SHA256
		if r.SigURL != "" {
			if entry.Signatures == nil {
				entry.Signatures = map[string]string{}
			}
			entry.Signatures[r.SigURL] = r.SigSHA
		}
		if arch == srcbuild.HostArch() {
			hostTarball = r.Tarball
		}
	}
	if m.Deps == nil {
		return nil
	}
	work, err := os.MkdirTemp(e.Workdir, m.Name+"-deps-")
	if err != nil {
		return fail(report.Lock, err)
	}
	defer os.RemoveAll(work)
	// lock siempre baja todo (no hay lockfile contra el que comparar una
	// copia guardada), pero guarda lo verificado para los builds.
	deps, sha, _, licenses, err := e.resolveDeps(ctx, m, source, hostTarball, work, time.Unix(entry.SourceDateEpoch, 0).UTC(), nil)
	if err != nil {
		return err
	}
	entry.Deps = deps
	entry.ZigdepsSHA256, entry.VendorSHA256 = "", ""
	setComponentSHA(entry, managerFor(m).Component(), sha)
	if m.Deps.Manager == "go" {
		e.goLockSummary(m, entry, licenses)
	}
	return nil
}

// goLockSummary imprime el resumen de lock de un paquete en Go
// (contracts/level2-go.md §3): toolchain, módulos verificados y, por
// licencia, los módulos que la tienen (insumo del debian/copyright, FR-008).
func (e *Env) goLockSummary(m *manifest.Manifest, entry *lock.Entry, licenses map[string][]string) {
	sig := "sin firma"
	if s := m.Toolchain.Signing; s != nil {
		sig = "firma " + s.Kind() + " ok"
	}
	var tcs []string
	for _, a := range slices.Sorted(maps.Keys(entry.Toolchain)) {
		tcs = append(tcs, a+" "+entry.Toolchain[a])
	}
	e.Out.Line("toolchain go %s: %s (%s)", m.Toolchain.Version, strings.Join(tcs, ", "), sig)
	remote, local := 0, 0
	for _, d := range entry.Deps {
		if d.Local() {
			local++
		} else {
			remote++
		}
	}
	extra := ""
	if local > 0 {
		extra = fmt.Sprintf(", %d reemplazos locales", local)
	}
	e.Out.Line("módulos de go: %d verificados contra go.sum%s (vendor %s)", remote, extra, entry.VendorSHA256)
	e.Out.Line("licencias de los módulos:")
	for _, id := range slices.Sorted(maps.Keys(licenses)) {
		e.Out.Line("  %s: %s", id, strings.Join(licenses[id], ", "))
	}
}

// resolveDeps extrae el fuente y el toolchain del host en work, resuelve las
// dependencias con el gestor del manifiesto (Zig o Go), pasa el gate de
// licencias de cada una (FR-027; specs/013 FR-008) y construye su componente
// determinista. Devuelve las dependencias, el sha256 del componente y su
// ruta (work/<componente>.tar.xz), y por licencia las dependencias que la
// tienen.
//
// expected (dependencias del lockfile) permite a Zig reutilizar las copias ya
// verificadas cuyo árbol da exactamente el sha256 registrado.
func (e *Env) resolveDeps(ctx context.Context, m *manifest.Manifest, source, toolchainTarball, work string, mtime time.Time,
	expected []lock.Dep) ([]lock.Dep, string, string, map[string][]string, error) {
	fail := func(stage report.Stage, err error) error { return report.Wrap(err, stage, m.Name, m.Version, "") }
	mgr := managerFor(m)
	src, tc := filepath.Join(work, "src"), filepath.Join(work, "toolchain")
	if err := os.MkdirAll(src, 0o755); err != nil {
		return nil, "", "", nil, fail(report.Lock, err)
	}
	if out, err := exec.CommandContext(ctx, "tar", "-xf", source, "-C", src, "--strip-components=1",
		"--no-same-owner").CombinedOutput(); err != nil {
		return nil, "", "", nil, fail(report.Lock, fmt.Errorf("extraer el fuente: %v: %s", err, out))
	}
	if err := supply.ExtractToolchain(ctx, toolchainTarball, tc); err != nil {
		return nil, "", "", nil, fail(report.Toolchain, err)
	}
	tree, list, err := mgr.Resolve(ctx, e, m, src, tc, work, expected)
	if err != nil {
		return nil, "", "", nil, fail(report.Deps, err)
	}
	licenses, err := e.depsLicenses(m, mgr, tree, list)
	if err != nil {
		return nil, "", "", nil, fail(report.License, err)
	}
	comp := filepath.Join(work, mgr.Component()+".tar.xz")
	if err := srcpkg.BuildComponent(ctx, tree, mgr.Component(), mtime, comp); err != nil {
		return nil, "", "", nil, fail(report.Source, err)
	}
	sha, err := fetchSHA(comp)
	if err != nil {
		return nil, "", "", nil, fail(report.Source, err)
	}
	return list, sha, comp, licenses, nil
}

// mustRender renderiza una plantilla del manifiesto sin arquitectura.
func mustRender(m *manifest.Manifest, tmpl string) string {
	u, _ := m.RenderURL(tmpl, "")
	return u
}

// toolchainFile es el contenido de debian/upstream/toolchain (research D3).
// Lleva lo necesario para que cualquiera lo baje y lo verifique por su
// cuenta (guía de recompilación, FR-024a): URL y sha256 por arquitectura y,
// si upstream firma con minisign, la llave fijada y la URL de cada firma; si
// firma con GPG, el fingerprint, la ruta de la llave dentro del paquete
// fuente y la URL de cada firma .asc (specs/013, contracts §5).
func toolchainFile(m *manifest.Manifest, entry *lock.Entry, arches []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "name: %s\nversion: %s\n", m.Toolchain.Name, m.Toolchain.Version)
	sig := m.Toolchain.Signing
	if sig != nil && sig.Minisign != nil {
		fmt.Fprintf(&b, "minisign_key: %s\n", sig.Minisign.Key)
	}
	if sig != nil && sig.GPG != nil {
		fmt.Fprintf(&b, "gpg_fingerprint: %s\ngpg_key: %s\n", sig.GPG.Fingerprint, srcpkg.ToolchainKeyPath)
	}
	for _, a := range arches {
		u, _ := m.Toolchain.RenderURL(m.Toolchain.URL, a)
		line := fmt.Sprintf("%s: {url: %s, sha256: %s", a, u, entry.Toolchain[a])
		if sig != nil && sig.Minisign != nil {
			su, _ := m.Toolchain.RenderURL(sig.Minisign.File, a)
			line += ", minisig: " + su
		}
		if sig != nil && sig.GPG != nil {
			su, _ := m.Toolchain.RenderURL(sig.GPG.File, a)
			line += ", asc: " + su
		}
		fmt.Fprintf(&b, "%s}\n", line)
	}
	return b.String()
}

// fetchSHA es el sha256 de un archivo.
func fetchSHA(p string) (string, error) { return fetch.SHA256File(p) }
