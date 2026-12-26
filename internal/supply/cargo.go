package supply

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"debfactory/internal/cargolock"
	"debfactory/internal/container"
	"debfactory/internal/fetch"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
)

// CargoFetcher hace lo que necesita la red o el toolchain de Rust
// (specs/014, research D3 y D4); las pruebas lo sustituyen por uno falso.
type CargoFetcher interface {
	// Vendor corre `cargo vendor --locked` sobre src (solo lectura) y deja
	// el árbol en out; los .crate quedan en Cache()/registry/cache/.
	Vendor(ctx context.Context, src, out string) error
	// Clone deja en dst el árbol del repositorio url en commit, sin .git, y
	// devuelve el commit que dio `git rev-parse HEAD`.
	Clone(ctx context.Context, url, commit, dst string) (string, error)
	// Tree corre `cargo tree --locked --offline -e normal,build --prefix
	// none -f '{p}'` con args sobre src, sin red, con las fuentes
	// reemplazadas por vendor (config es la sustitución, con directory
	// vacío: el fetcher pone la ruta que ve cargo).
	Tree(ctx context.Context, src, vendor, config string, args []string) ([]byte, error)
	// Cache es el CARGO_HOME del host.
	Cache() string
}

// CratesURL es la URL de descarga de un crate de crates.io.
func CratesURL(name, version string) string {
	return "https://static.crates.io/crates/" + name + "/" + name + "-" + version + ".crate"
}

// LinuxTargets son los objetivos de una compilación sin targets: los dos de
// Linux que se publican (research D4).
var LinuxTargets = []string{"aarch64-unknown-linux-gnu", "x86_64-unknown-linux-gnu"}

// CargoOptions es lo que el manifiesto dice sobre los crates.
type CargoOptions struct {
	Label       string // "<paquete> <versión>", para los mensajes
	Builds      []cargolock.Build
	Remove      []manifest.PathReason
	Regenerated []manifest.PathReason
}

// CargoResult es el vendor verificado.
type CargoResult struct {
	Deps        []lock.Dep        // crates del cierre, por (nombre, versión)
	Dirs        map[string]string // "<n> <v>" -> directorio dentro de vendor
	GitRoots    map[string]string // commit -> clon del repositorio (licencias, D10)
	Dir         string            // directorio del componente en el fuente: vendor o cargo-vendor
	Replacement string            // cargo-config.toml del paquete fuente (directory = "../<Dir>")
	Stubs       int               // crates fuera del cierre
	Git         int               // crates del cierre que vienen de git
	Removed     int               // archivos quitados por deps.remove
	Regenerated int               // archivos del fuente cubiertos por regenerated
}

// ResolveCargoCrates vendoriza los crates de src con f en out y los
// verifica (research D3): cada .crate de crates.io contra el checksum de
// Cargo.lock y cada archivo vendorizado contra su .crate; cada crate de git
// contra un clon propio del commit fijado. Luego deja solo el cierre de las
// compilaciones declaradas (D4; lo demás, stubs), aplica deps.remove y
// rechaza binarios precompilados en el cierre y en el fuente (D9). gitDir
// guarda los clones.
func ResolveCargoCrates(ctx context.Context, src string, f CargoFetcher, out, gitDir string, o CargoOptions) (*CargoResult, error) {
	dir := "vendor"
	if _, err := os.Lstat(filepath.Join(src, dir)); err == nil {
		// Es código de upstream (atuin: un crate modificado que el workspace
		// usa por ruta): se queda y los crates verificados van aparte
		// (specs/017, FR-006).
		dir = "cargo-vendor"
		if _, err := os.Lstat(filepath.Join(src, dir)); err == nil {
			return nil, fmt.Errorf("el fuente de %s ya trae vendor/ y cargo-vendor/; no queda directorio para los crates", o.Label)
		}
	}
	data, err := os.ReadFile(filepath.Join(src, "Cargo.lock"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("el fuente de %s no trae Cargo.lock", o.Label)
	}
	if err != nil {
		return nil, err
	}
	if err := checkCargoConfig(src, o.Label); err != nil {
		return nil, err
	}
	res := &CargoResult{Dir: dir, Dirs: map[string]string{}, GitRoots: map[string]string{}}
	if res.Regenerated, err = checkSourcePrebuilt(src, o); err != nil {
		return nil, err
	}
	pkgs, err := cargolock.ParseLock(data)
	if err != nil {
		return nil, err
	}
	var ext []cargolock.Package
	for _, p := range pkgs {
		switch p.Source.Kind() {
		case cargolock.Local:
			continue
		case cargolock.Unknown:
			return nil, fmt.Errorf("crate %s: origen %s no admitido (solo crates.io y git)", p.ID(), p.Source)
		case cargolock.Git:
			if _, err := p.Source.GitCommit(); err != nil {
				return nil, fmt.Errorf("crate %s: el origen git %s no fija un commit completo", p.ID(), p.Source)
			}
		}
		ext = append(ext, p)
	}
	if len(ext) == 0 {
		return nil, fmt.Errorf("%s: no hay crates externos que vendorizar; quita deps del manifiesto", o.Label)
	}
	res.Replacement = cargolock.SourceReplacement(pkgs, "../"+dir)
	if err := f.Vendor(ctx, src, out); err != nil {
		return nil, &FetchError{fmt.Errorf("cargo vendor: %v", err)}
	}
	if err := vendorDirs(out, ext, res.Dirs); err != nil {
		return nil, err
	}
	closure, err := cargoClosure(ctx, f, src, out, pkgs, o.Builds)
	if err != nil {
		return nil, err
	}
	var kept []cargolock.Package
	for _, p := range ext {
		if closure == nil || closure[p.ID()] {
			kept = append(kept, p)
			continue
		}
		if err := stubCrate(filepath.Join(out, res.Dirs[p.ID()]), p); err != nil {
			return nil, err
		}
		res.Stubs++
	}
	// Verificación de lo que queda, antes de tocarlo.
	clones := map[string]string{}
	for _, p := range kept {
		dir := filepath.Join(out, res.Dirs[p.ID()])
		if p.Source.Kind() == cargolock.Registry {
			if err := verifyRegistryCrate(f.Cache(), dir, p); err != nil {
				return nil, err
			}
			continue
		}
		commit, _ := p.Source.GitCommit()
		root, ok := clones[commit]
		if !ok {
			url, _ := p.Source.GitURL()
			root = filepath.Join(gitDir, commit)
			got, err := f.Clone(ctx, url, commit, root)
			if err != nil {
				return nil, &FetchError{fmt.Errorf("crate %s: clonar %s: %v", p.ID(), url, err)}
			}
			if got != commit {
				return nil, fmt.Errorf("crate %s: el clon de %s está en %s, no en %s", p.ID(), url, got, commit)
			}
			clones[commit] = root
			res.GitRoots[commit] = root
		}
		if err := verifyGitCrate(root, dir, p, commit); err != nil {
			return nil, err
		}
	}
	if res.Removed, err = ApplyRemove(out, o.Remove); err != nil {
		return nil, err
	}
	for _, p := range kept {
		bins, err := FindPrebuilt(filepath.Join(out, res.Dirs[p.ID()]))
		if err != nil {
			return nil, err
		}
		if len(bins) > 0 {
			b := bins[0]
			return nil, fmt.Errorf("crate %s: %s/%s es un binario precompilado (%s); quítalo en deps.remove si el build no lo usa",
				p.ID(), res.Dirs[p.ID()], b.Path, b.Kind)
		}
	}
	for _, p := range cargolock.SortedIDs(kept) {
		d := lock.Dep{Name: p.Name, Version: p.Version}
		if p.Source.Kind() == cargolock.Registry {
			d.URL, d.Hash, d.SHA256 = CratesURL(p.Name, p.Version), "sha256:"+p.Checksum, p.Checksum
		} else {
			commit, _ := p.Source.GitCommit()
			url, _ := p.Source.GitURL()
			d.URL, d.Hash = url+"#"+commit, "git:"+commit
			if d.SHA256, err = TreeSHA256(filepath.Join(out, res.Dirs[p.ID()])); err != nil {
				return nil, err
			}
			res.Git++
		}
		res.Deps = append(res.Deps, d)
	}
	return res, nil
}

// vendorDirs llena dirs ("<n> <v>" -> directorio) leyendo el Cargo.toml de
// cada directorio de vendor: cargo usa <n> o, con versiones repetidas,
// <n>-<v>. Cada crate externo MUST tener el suyo, y no puede sobrar ninguno.
func vendorDirs(vendor string, ext []cargolock.Package, dirs map[string]string) error {
	ents, err := os.ReadDir(vendor)
	if err != nil {
		return fmt.Errorf("cargo vendor no dejó el árbol: %v", err)
	}
	want := map[string]bool{}
	for _, p := range ext {
		want[p.ID()] = true
	}
	for _, en := range ents {
		if !en.IsDir() {
			return fmt.Errorf("vendor/%s: no es un directorio", en.Name())
		}
		data, err := os.ReadFile(filepath.Join(vendor, en.Name(), "Cargo.toml"))
		if err != nil {
			return fmt.Errorf("vendor/%s: %v", en.Name(), err)
		}
		n, v, err := cargolock.PackageID(data)
		if err != nil {
			return fmt.Errorf("vendor/%s: %v", en.Name(), err)
		}
		id := n + " " + v
		if !want[id] {
			return fmt.Errorf("vendor/%s: %s no está en Cargo.lock", en.Name(), id)
		}
		if prev, dup := dirs[id]; dup {
			return fmt.Errorf("vendor: %s aparece en %s y en %s", id, prev, en.Name())
		}
		dirs[id] = en.Name()
	}
	for _, p := range ext {
		if dirs[p.ID()] == "" {
			return fmt.Errorf("crate %s: cargo vendor no lo dejó en vendor/", p.ID())
		}
	}
	return nil
}

// cargoClosure es la unión de los crates de cada compilación (research D4):
// `cargo tree` por compilación, y por cada objetivo de Linux si no declara
// targets. Sin builds devuelve nil: todos los crates son el cierre.
func cargoClosure(ctx context.Context, f CargoFetcher, src, vendor string, pkgs []cargolock.Package, builds []cargolock.Build) (map[string]bool, error) {
	if len(builds) == 0 {
		return nil, nil
	}
	cfg := cargolock.SourceReplacement(pkgs, "")
	out := map[string]bool{}
	for _, b := range builds {
		targets := b.Targets
		if len(targets) == 0 {
			targets = LinuxTargets
		}
		for _, t := range targets {
			bb := b
			bb.Targets = []string{t}
			raw, err := f.Tree(ctx, src, vendor, cfg, bb.Args())
			if err != nil {
				return nil, fmt.Errorf("cargo tree (%s, %s): %v", b.Name, t, err)
			}
			ids, err := cargolock.ParseTree(raw)
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				if !id.Local {
					out[id.String()] = true
				}
			}
		}
	}
	return out, nil
}

// stubCrate deja un crate fuera del cierre como stub (research D4): su
// Cargo.toml (cargo lo lee para resolver), un src/lib.rs vacío y un
// .cargo-checksum.json sin archivos. El contenido es el mismo en cada corrida.
func stubCrate(dir string, p cargolock.Package) error {
	toml, err := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "Cargo.toml"), stubManifest(toml), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "lib.rs"), nil, 0o644); err != nil {
		return err
	}
	c := &cargolock.Checksum{Files: map[string]string{}}
	if p.Source.Kind() == cargolock.Registry {
		sum := p.Checksum
		c.Package = &sum
	}
	return cargolock.WriteChecksum(filepath.Join(dir, ".cargo-checksum.json"), c)
}

// stubManifest quita del Cargo.toml de un stub las tablas [[bin]],
// [[example]], [[test]] y [[bench]]: sin ruta, cargo busca sus archivos (que el
// stub no tiene) y falla al cargar el manifiesto aunque el crate no se compile.
// cargo publish normaliza el Cargo.toml, así que cada tabla empieza en su
// propia línea.
func stubManifest(toml []byte) []byte {
	var out []string
	skip := false
	for _, l := range strings.SplitAfter(string(toml), "\n") {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "[") {
			switch strings.ReplaceAll(t, " ", "") {
			case "[[bin]]", "[[example]]", "[[test]]", "[[bench]]":
				skip = true
			default:
				skip = false
			}
		}
		if !skip {
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, ""))
}

// verifyRegistryCrate: el .crate que bajó cargo da el checksum de
// Cargo.lock, el .cargo-checksum.json lo repite, y cada archivo vendorizado
// es el del .crate (cargo vendor solo omite .gitignore y similares).
func verifyRegistryCrate(cargoHome, dir string, p cargolock.Package) error {
	matches, _ := filepath.Glob(filepath.Join(cargoHome, "registry", "cache", "*", p.Name+"-"+p.Version+".crate"))
	if len(matches) == 0 {
		return fmt.Errorf("crate %s: cargo no dejó su .crate en la caché", p.ID())
	}
	sort.Strings(matches)
	crate := matches[0]
	got, err := fetch.SHA256File(crate)
	if err != nil {
		return err
	}
	if got != p.Checksum {
		return &HashMismatchError{Name: p.ID(), URL: CratesURL(p.Name, p.Version), Declared: p.Checksum, Got: got, Crate: true}
	}
	sum, err := cargolock.ReadChecksum(filepath.Join(dir, ".cargo-checksum.json"))
	if err != nil {
		return fmt.Errorf("crate %s: %v", p.ID(), err)
	}
	if sum.Package == nil || *sum.Package != p.Checksum {
		return fmt.Errorf("crate %s: .cargo-checksum.json no da el checksum de Cargo.lock", p.ID())
	}
	files, err := readCrate(crate, p.Name+"-"+p.Version)
	if err != nil {
		return fmt.Errorf("crate %s: %v", p.ID(), err)
	}
	return compareTree(dir, func(rel string, data []byte) error {
		want, ok := files[rel]
		switch {
		case !ok:
			return fmt.Errorf("crate %s: %s no está en el .crate", p.ID(), rel)
		case !bytes.Equal(want, data):
			return fmt.Errorf("crate %s: %s no coincide con el .crate", p.ID(), rel)
		}
		return nil
	}, ".cargo-checksum.json")
}

// verifyGitCrate: cada archivo vendorizado (salvo Cargo.toml, que cargo
// normaliza, y .cargo-checksum.json) es el del directorio del crate en el
// clon del commit. Que falte uno no es un error.
func verifyGitCrate(root, dir string, p cargolock.Package, commit string) error {
	sub, err := findGitCrate(root, p.Name)
	if err != nil {
		return fmt.Errorf("crate %s (git %s): %v", p.ID(), commit, err)
	}
	return compareTree(dir, func(rel string, data []byte) error {
		want, err := os.ReadFile(filepath.Join(sub, filepath.FromSlash(rel)))
		switch {
		case errors.Is(err, os.ErrNotExist):
			return fmt.Errorf("crate %s (git %s): %s no está en el commit", p.ID(), commit, rel)
		case err != nil:
			return err
		case !bytes.Equal(want, data):
			return fmt.Errorf("crate %s (git %s): %s no coincide con el commit", p.ID(), commit, rel)
		}
		return nil
	}, ".cargo-checksum.json", "Cargo.toml")
}

// findGitCrate busca en el clon el directorio cuyo Cargo.toml declara el
// paquete name.
func findGitCrate(root, name string) (string, error) {
	var found []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "target") {
			return filepath.SkipDir
		}
		if d.Name() != "Cargo.toml" || !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if n, ok := packageName(data); ok && n == name {
			found = append(found, filepath.Dir(p))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(found) != 1 {
		return "", fmt.Errorf("el commit tiene %d paquetes llamados %s", len(found), name)
	}
	return found[0], nil
}

// packageName es el nombre de [package] de un Cargo.toml de un repositorio
// (la versión puede venir del workspace).
func packageName(data []byte) (string, bool) {
	n, _, err := cargolock.PackageID(data)
	if err == nil {
		return n, true
	}
	n, err = cargolock.PackageName(data)
	return n, err == nil && n != ""
}

// compareTree llama a check con cada archivo regular de dir (ruta con /),
// salvo los nombres de skip en la raíz. Un enlace u otro tipo es un error.
func compareTree(dir string, check func(rel string, data []byte) error, skip ...string) error {
	return filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			return nil
		}
		if slices.Contains(skip, rel) {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: %s no es un archivo regular", filepath.Base(dir), rel)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return check(rel, data)
	})
}

// readCrate lee un .crate (tar.gz con todo bajo <n>-<v>/): ruta -> contenido.
func readCrate(file, prefix string) (map[string][]byte, error) {
	fh, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	gz, err := gzip.NewReader(fh)
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		rel, ok := strings.CutPrefix(path.Clean(h.Name), prefix+"/")
		if !ok {
			return nil, fmt.Errorf("%s: fuera de %s/", h.Name, prefix)
		}
		if out[rel], err = io.ReadAll(tr); err != nil {
			return nil, err
		}
	}
}

// checkSourcePrebuilt: los binarios del fuente de upstream MUST estar en
// regenerated, y cada ruta de regenerated MUST existir (research D9).
// Devuelve cuántos archivos cubre regenerated.
func checkSourcePrebuilt(src string, o CargoOptions) (int, error) {
	for i, r := range o.Regenerated {
		st, err := os.Lstat(filepath.Join(src, filepath.FromSlash(strings.TrimSuffix(r.Path, "/"))))
		if err != nil || strings.HasSuffix(r.Path, "/") != st.IsDir() {
			return 0, fmt.Errorf("regenerated[%d]: %s no está en el fuente", i, r.Path)
		}
	}
	bins, err := FindPrebuilt(src)
	if err != nil {
		return 0, err
	}
	for _, b := range bins {
		if _, ok := covered(b.Path, o.Regenerated); !ok {
			return 0, fmt.Errorf("el fuente de %s trae un binario precompilado: %s (%s); decláralo en regenerated si debian/rules lo regenera",
				o.Label, b.Path, b.Kind)
		}
	}
	n := 0
	err = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if _, ok := covered(filepath.ToSlash(rel), o.Regenerated); ok {
			n++
		}
		return nil
	})
	return n, err
}

// checkCargoConfig aplica la regla de research D3 punto 5: la configuración
// de cargo del fuente no puede cambiar de dónde salen los crates ni qué
// herramientas corren. Sin excepciones.
func checkCargoConfig(src, label string) error {
	for _, name := range []string{".cargo/config.toml", ".cargo/config"} {
		data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(name)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		entries, err := cargolock.ConfigKeys(data)
		if err != nil {
			return fmt.Errorf("el fuente de %s trae %s ilegible: %v", label, name, err)
		}
		for _, e := range entries {
			if forbiddenCargoKey(e) {
				return fmt.Errorf("el fuente de %s trae %s con %s; no se admite (cambia orígenes o herramientas de cargo)", label, name, e.Key)
			}
		}
	}
	return nil
}

func forbiddenCargoKey(e cargolock.ConfigEntry) bool {
	parts := strings.Split(e.Key, ".")
	switch parts[0] {
	// include: cargo leería otros archivos de configuración que esta
	// revisión no ve.
	case "source", "patch", "paths", "registry", "registries", "net", "http", "credential-alias", "unstable", "include":
		return true
	case "build":
		if len(parts) == 2 {
			switch parts[1] {
			case "rustc", "rustc-wrapper", "rustc-workspace-wrapper", "rustdoc":
				return true
			case "rustflags":
				return badRustflags(e.Values)
			}
		}
	case "target":
		if len(parts) >= 3 {
			switch parts[len(parts)-1] {
			case "linker", "runner":
				return true
			case "rustflags":
				return badRustflags(e.Values)
			}
		}
	case "env":
		if len(parts) >= 2 {
			v := parts[1]
			for _, pre := range []string{"CC", "CXX", "AR", "LD", "RUSTC", "RUSTDOC", "PKG_CONFIG", "CARGO"} {
				if strings.HasPrefix(v, pre) {
					return true
				}
			}
			return strings.HasSuffix(v, "_WRAPPER")
		}
	}
	return false
}

// badRustflags: flags que cambian el enlazador (-C linker=, -C
// linker-flavor=, -fuse-ld= por link-arg o link-args).
func badRustflags(vals []string) bool {
	flat := strings.Join(vals, " ")
	for _, s := range []string{"linker=", "linker-flavor=", "-fuse-ld="} {
		if strings.Contains(flat, s) {
			return true
		}
	}
	return false
}

// cargoFetchImage tiene certificados y git (para clonar los crates de git).
const cargoFetchImage = "debfactory-depsfetch"

// ContainerCargoFetcher corre cargo y git con el toolchain verificado en un
// contenedor de Debian, como el usuario del host: ningún binario de upstream
// corre en el host. vendor y clone tienen red; tree no.
type ContainerCargoFetcher struct {
	toolchain, cache string
	// Mounts se agregan a vendor y clone. Solo las pruebas lo usan: el e2e
	// monta en /git el repositorio del crate de git del fixture (file://).
	Mounts []container.Mount
	// Env se agrega al entorno del contenedor. Solo las pruebas lo usan: el
	// e2e de submódulos permite file:// a git (protocol.file.allow).
	Env []string
}

// NewContainerCargoFetcher prepara la imagen y la caché de cargo (CARGO_HOME).
func NewContainerCargoFetcher(ctx context.Context, toolchain, cache string) (*ContainerCargoFetcher, error) {
	if err := container.EnsureImage(ctx, cargoFetchImage,
		"FROM debian:trixie\nRUN "+container.AptRetry("apt-get update && apt-get install -y --no-install-recommends ca-certificates git")+" && rm -rf /var/lib/apt/lists/*\n",
		"", imageMaxAge); err != nil {
		return nil, &FetchError{fmt.Errorf("imagen para bajar crates: %v", err)}
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return nil, err
	}
	return &ContainerCargoFetcher{toolchain: toolchain, cache: cache}, nil
}

// Cache implementa CargoFetcher.
func (c *ContainerCargoFetcher) Cache() string { return c.cache }

// Close no hace nada: cada llamada es un contenedor de una sola vez.
func (c *ContainerCargoFetcher) Close() {}

var cargoEnv = []string{"CARGO_HOME=/cache", "HOME=/tmp", "CARGO_TERM_COLOR=never", "CARGO_REGISTRIES_CRATES_IO_PROTOCOL=sparse",
	"PATH=/opt/toolchain/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}

func (c *ContainerCargoFetcher) run(ctx context.Context, network string, mounts []container.Mount, workdir string, cmd ...string) ([]byte, error) {
	res, err := container.Run(ctx, container.Opts{
		Image:   cargoFetchImage,
		Network: network,
		User:    fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		Env:     append(slices.Clone(cargoEnv), c.Env...),
		Workdir: workdir,
		Mounts:  append([]container.Mount{{Src: c.toolchain, Dst: "/opt/toolchain", ReadOnly: true}, {Src: c.cache, Dst: "/cache"}}, mounts...),
		Cmd:     cmd,
	})
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, errors.New(strings.Join(container.TailLines(append(res.Stdout, res.Stderr...), 8), " | "))
	}
	return res.Stdout, nil
}

// Vendor implementa CargoFetcher. La configuración de cargo del fuente ya se
// revisó (checkCargoConfig) y CARGO_HOME es la caché propia: crates.io y los
// repositorios de Cargo.lock son los únicos orígenes.
func (c *ContainerCargoFetcher) Vendor(ctx context.Context, src, out string) error {
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	_, err := c.run(ctx, "bridge", append([]container.Mount{{Src: src, Dst: "/src", ReadOnly: true}, {Src: parent, Dst: "/out"}}, c.Mounts...), "/src",
		"cargo", "vendor", "--locked", "--manifest-path", "/src/Cargo.toml", "/out/"+filepath.Base(out))
	return err
}

// Clone implementa CargoFetcher: git fetch --depth 1 del commit y sus
// submódulos, en los commits que fija el árbol (cargo también los trae y
// cargo vendor copia sus archivos). Se borran los .git, también los de los
// submódulos.
func (c *ContainerCargoFetcher) Clone(ctx context.Context, url, commit, dst string) (string, error) {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	script := `set -eu
cd /dst
git init -q .
git fetch -q --depth 1 "$1" "$2"
git -c advice.detachedHead=false checkout -q FETCH_HEAD
git submodule -q update --init --recursive --depth 1 >&2
git rev-parse HEAD
find . -name .git -prune -exec rm -rf {} +
`
	out, err := c.run(ctx, "bridge", append([]container.Mount{{Src: dst, Dst: "/dst"}}, c.Mounts...), "/dst", "sh", "-c", script, "sh", url, commit)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Tree implementa CargoFetcher, sin red.
func (c *ContainerCargoFetcher) Tree(ctx context.Context, src, vendor, config string, args []string) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "debfactory-cargo-tree-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	cfg := strings.Replace(config, "directory = \"\"", "directory = \"/vendor\"", 1)
	if err := os.WriteFile(filepath.Join(tmp, "config.toml"), []byte(cfg), 0o644); err != nil {
		return nil, err
	}
	cmd := append([]string{"cargo", "tree", "--locked", "--offline", "--config", "/cfg/config.toml",
		"--manifest-path", "/src/Cargo.toml", "-e", "normal,build", "--prefix", "none", "-f", "{p}"}, args...)
	return c.run(ctx, "none", []container.Mount{{Src: src, Dst: "/src", ReadOnly: true}, {Src: vendor, Dst: "/vendor", ReadOnly: true},
		{Src: tmp, Dst: "/cfg", ReadOnly: true}}, "/src", cmd...)
}
