package build

import (
	"context"
	"errors"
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
	comps, err := e.toolchainComponents(ctx, m, nil)
	if err != nil {
		return fail(report.Toolchain, err)
	}
	for _, c := range comps.results {
		if entry.ToolchainComponents == nil {
			entry.ToolchainComponents = map[string]string{}
		}
		entry.ToolchainComponents[c.URL] = c.SHA256
		if c.SigURL != "" {
			if entry.Signatures == nil {
				entry.Signatures = map[string]string{}
			}
			entry.Signatures[c.SigURL] = c.SigSHA
		}
	}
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
	host := hostToolchain{tarball: hostTarball, triple: rustTriple(m, srcbuild.HostArch()), components: comps.paths()}
	mgr := managerFor(m)
	deps, sha, _, licenses, err := e.resolveDeps(ctx, m, mgr, source, host, work, time.Unix(entry.SourceDateEpoch, 0).UTC(), nil)
	if err != nil {
		return err
	}
	if none := licenses[NoLicense]; len(none) > 0 {
		e.Out.Line("aviso: %d dependencias sin archivo de licencia (no bloquean el paquete): %s", len(none), strings.Join(none, ", "))
		if e.OnNoLicense != nil {
			e.OnNoLicense(none)
		}
	}
	entry.Deps = deps
	entry.ZigdepsSHA256, entry.VendorSHA256 = "", ""
	setComponentSHA(entry, mgr.Dir(), sha)
	switch m.Deps.Manager {
	case "go":
		e.goLockSummary(m, entry, licenses)
	case "cargo":
		e.cargoLockSummary(m, entry, mgr.(*cargoManager).res, licenses)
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
func (e *Env) resolveDeps(ctx context.Context, m *manifest.Manifest, mgr depsManager, source string, host hostToolchain, work string, mtime time.Time,
	expected []lock.Dep) ([]lock.Dep, string, string, map[string][]string, error) {
	fail := func(stage report.Stage, err error) error { return report.Wrap(err, stage, m.Name, m.Version, "") }
	src, tc := filepath.Join(work, "src"), filepath.Join(work, "toolchain")
	if err := os.MkdirAll(src, 0o755); err != nil {
		return nil, "", "", nil, fail(report.Lock, err)
	}
	if out, err := exec.CommandContext(ctx, "tar", "-xf", source, "-C", src, "--strip-components=1",
		"--no-same-owner").CombinedOutput(); err != nil {
		return nil, "", "", nil, fail(report.Lock, fmt.Errorf("extraer el fuente: %v: %s", err, out))
	}
	// Los parches del paquete van antes de resolver: las dependencias son
	// las del árbol que se compila.
	patches, err := applyPatches(ctx, filepath.Join(e.Root, m.DebianDir()), src)
	if err != nil {
		return nil, "", "", nil, fail(report.Source, err)
	}
	if len(patches) > 0 {
		e.Out.Line("parches de debian/patches aplicados antes de resolver las dependencias: %s", strings.Join(patches, ", "))
	}
	if err := supply.ExtractToolchain(ctx, host.tarball, tc, host.triple, host.components); err != nil {
		return nil, "", "", nil, fail(report.Toolchain, err)
	}
	tree, list, err := mgr.Resolve(ctx, e, m, src, tc, work, expected)
	if err != nil {
		var hm *supply.HashMismatchError
		if errors.As(err, &hm) {
			return nil, "", "", nil, fail(report.Verify, err)
		}
		// Un fallo de descarga puede ser pasajero; el resto no se arregla
		// reintentando (specs/017, D3).
		var fe *supply.FetchError
		if errors.As(err, &fe) {
			return nil, "", "", nil, fail(report.Fetch, err)
		}
		return nil, "", "", nil, fail(report.Deps, err)
	}
	licenses, err := e.depsLicenses(m, mgr, tree, list)
	if err != nil {
		return nil, "", "", nil, fail(report.License, err)
	}
	if _, ok := mgr.(goManager); ok {
		if err := e.upstreamVendorLicenses(m, src, licenses); err != nil {
			return nil, "", "", nil, fail(report.License, err)
		}
	}
	comp := filepath.Join(work, mgr.Dir()+".tar.xz")
	if err := srcpkg.BuildComponent(ctx, tree, mgr.Dir(), mtime, comp); err != nil {
		return nil, "", "", nil, fail(report.Source, err)
	}
	sha, err := fetchSHA(comp)
	if err != nil {
		return nil, "", "", nil, fail(report.Source, err)
	}
	return list, sha, comp, licenses, nil
}

// hostToolchain es el toolchain del host verificado, para resolver las
// dependencias: el tarball y, en Rust, el triple y los componentes extra.
type hostToolchain struct {
	tarball, triple string
	components      []string
}

// rustTriple es el triple del instalador de Rust de una arquitectura
// (arch_map + -unknown-linux-gnu; specs/014, research D1); vacío en otros
// toolchains.
func rustTriple(m *manifest.Manifest, arch string) string {
	if m.Toolchain == nil || m.Toolchain.Name != "rust" {
		return ""
	}
	return m.Toolchain.ArchMap[arch] + "-unknown-linux-gnu"
}

// verifiedComponents son los componentes del toolchain ya verificados.
type verifiedComponents struct{ results []supply.ComponentResult }

func (v verifiedComponents) paths() []string {
	var out []string
	for _, r := range v.results {
		out = append(out, r.Tarball)
	}
	return out
}

// toolchainComponents baja y verifica toolchain.components (specs/014,
// research D1). Con entry (build), exige que el lockfile tenga exactamente
// esos componentes y sus sha256; sin entry (lock), los fija.
func (e *Env) toolchainComponents(ctx context.Context, m *manifest.Manifest, entry *lock.Entry) (verifiedComponents, error) {
	t := m.Toolchain
	if t == nil || len(t.Components) == 0 {
		if entry != nil && len(entry.ToolchainComponents) > 0 {
			return verifiedComponents{}, fmt.Errorf("el lockfile tiene toolchain_components y el manifiesto no; ejecuta `debfactory lock %s`", m.Name)
		}
		return verifiedComponents{}, nil
	}
	v := &supply.Verifier{Root: e.Root, Pkg: m.Name, Sigstore: e.Sigstore}
	var want, wantSig map[string]string
	if entry != nil {
		want, wantSig = entry.ToolchainComponents, entry.Signatures
		if want == nil {
			want = map[string]string{}
		}
		if len(want) != len(t.Components) {
			return verifiedComponents{}, fmt.Errorf("toolchain_components del lockfile no corresponde a toolchain.components (%d frente a %d); ejecuta `debfactory lock %s`",
				len(want), len(t.Components), m.Name)
		}
	}
	rs, err := supply.FetchToolchainComponents(ctx, e.Fetcher, v, t, want, wantSig)
	if err != nil {
		return verifiedComponents{}, err
	}
	return verifiedComponents{results: rs}, nil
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
	rust := m.Toolchain.Name == "rust"
	if rust {
		b.WriteString("layout: rust-installer\n")
	}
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
		if rust {
			line += ", triple: " + rustTriple(m, a)
		}
		fmt.Fprintf(&b, "%s}\n", line)
	}
	// Rust (specs/014, contracts/level2-rust.md §5): componentes y rutas
	// regeneradas.
	for _, c := range m.Toolchain.Components {
		u, _ := m.Toolchain.ComponentURL(c.URL)
		line := fmt.Sprintf("component: {url: %s, sha256: %s", u, entry.ToolchainComponents[u])
		if c.Signature != "" {
			su, _ := m.Toolchain.ComponentURL(c.Signature)
			line += ", asc: " + su
		}
		fmt.Fprintf(&b, "%s}\n", line)
	}
	for _, r := range m.Regenerated {
		fmt.Fprintf(&b, "regenerated: %s\n", r.Path)
	}
	return b.String()
}

// fetchSHA es el sha256 de un archivo.
func fetchSHA(p string) (string, error) { return fetch.SHA256File(p) }
