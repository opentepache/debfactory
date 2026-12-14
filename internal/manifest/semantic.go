package manifest

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"debfactory/internal/config"
	"debfactory/internal/license"
	"debfactory/internal/lock"
	"debfactory/internal/report"
)

// Check aplica las reglas de data-model.md que el schema no expresa (FR-010).
// lk es el lockfile del paquete; puede ser nil si no se quiere comprobar la
// regla de revision.
func Check(m *Manifest, cfg *config.Config, lk *lock.File) error {
	c := &checker{m: m, cfg: cfg}
	c.name()
	tagOK := c.templates()
	if tagOK {
		if m.Level2() {
			c.sourceURL()
		} else {
			c.urls()
		}
	}
	c.forge()
	c.paths()
	c.summary()
	c.excludes()
	c.phase009()
	c.licenseExceptions()
	c.levelFields()
	if m.Level2() {
		c.level2()
	}
	if _, err := license.Parse(m.License.SPDX); err != nil {
		c.add("license.spdx", "%q no es SPDX (%v)", m.License.SPDX, err)
	}
	c.overrides()
	if tagOK {
		c.destinations()
	}
	c.commands()
	if m.Artifact.Format == "binary" && len(m.Install) != 1 {
		c.add("install", "con artifact.format binary debe haber exactamente un elemento")
	}
	if lk != nil {
		c.revision(lk)
	}
	return c.errs.Err()
}

type checker struct {
	m    *Manifest
	cfg  *config.Config
	errs report.Errors
}

func (c *checker) add(field, format string, args ...any) {
	c.errs = append(c.errs, validateErr(c.m.Name, c.m.Version, c.m.File, field, fmt.Sprintf(format, args...)))
}

func (c *checker) name() {
	if f := FileName(c.m.File); f != c.m.Name {
		c.add("name", "%q no coincide con el archivo %q", c.m.Name, f)
	}
	if slices.Contains(ReservedNames, c.m.Name) {
		c.add("name", "%q está reservado por el sitio web", c.m.Name)
	}
}

// field es un campo con plantilla y las variables que admite.
type field struct {
	name, value string
	vars        []string
}

var urlVars = []string{"version", "tag", "arch"}

func (c *checker) fields() []field {
	m := c.m
	fs := []field{
		{"tag", m.Tag, []string{"version"}},
		{"artifact.url", m.Artifact.URL, urlVars},
		{"license.file.archive", m.License.File.Archive, urlVars},
		{"license.file.repo", m.License.File.Repo, urlVars},
		{"test.expect", m.Test.Expect, urlVars},
		{"test.command", m.Test.Command, nil},
	}
	if m.Checksums != nil {
		fs = append(fs, field{"checksums.url", m.Checksums.URL, urlVars})
	}
	if m.Level2() {
		fs = append(fs, field{"source.url", m.Source.URL, []string{"version", "tag"}})
	}
	srcVars := urlVars
	if m.Artifact.Format == "binary" {
		srcVars = append([]string{"name"}, urlVars...)
	}
	for i, it := range m.Install {
		fs = append(fs,
			field{fmt.Sprintf("install[%d].src", i), it.Src, srcVars},
			field{fmt.Sprintf("install[%d].dst", i), it.Dst, nil})
	}
	for _, sc := range m.Completions.List() {
		fs = append(fs,
			field{"completions." + sc.Shell + ".file", sc.File, urlVars},
			field{"completions." + sc.Shell + ".generate", sc.Generate, nil})
	}
	for i, g := range m.Man {
		fs = append(fs, field{manField(i, g), g.File, urlVars})
	}
	return fs
}

// templates comprueba que solo se usan variables conocidas. Devuelve false si
// el tag no se puede renderizar o no es válido (el resto de comprobaciones de
// URL dependen de él).
func (c *checker) templates() bool {
	tagOK := true
	for _, f := range c.fields() {
		vars := Vars{}
		for _, v := range f.vars {
			vars[v] = "x"
		}
		if _, err := Render(f.value, vars); err != nil {
			c.add(f.name, "%v", err)
			if f.name == "tag" {
				tagOK = false
			}
		}
	}
	if tagOK {
		tag, _ := c.m.RenderedTag()
		if !safeSegment(tag) {
			c.add("tag", "%q no es un tag válido", tag)
			tagOK = false
		}
	}
	return tagOK
}

var segment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// safeSegment: un solo segmento de URL, sin "/" ni "..".
func safeSegment(s string) bool {
	return segment.MatchString(s) && !strings.Contains(s, "..")
}

// forge limita la forja codeberg al nivel 1 sin provenance: allí no hay
// atestaciones de GitHub ni el flujo de fuentes del nivel 2.
func (c *checker) forge() {
	if c.m.OnGitHub() {
		return
	}
	if c.m.Level2() {
		c.add("forge", "%s solo se admite en nivel 1", c.m.ForgeName())
	}
	if c.m.Provenance != nil {
		c.add("provenance", "las atestaciones solo existen con forge github")
	}
}

// urls exige que artifact.url y checksums.url apunten a un asset del release
// <tag> de upstream en su forja (constitución III). artifact.url MAY venir
// del dominio de homepage (el sitio de descargas oficial de upstream) solo
// con la firma de upstream fijada, como el fuente del nivel 2 (specs/009).
func (c *checker) urls() {
	type u struct{ name, tmpl string }
	list := []u{{"artifact.url", c.m.Artifact.URL}}
	if c.m.Checksums != nil {
		list = append(list, u{"checksums.url", c.m.Checksums.URL})
	}
	tag, _ := c.m.RenderedTag()
	prefix := c.m.ReleasePrefix(tag)
	for _, x := range list {
		for _, arch := range c.cfg.Arches {
			url, err := c.m.RenderURL(x.tmpl, arch)
			if err != nil {
				break // ya informado en templates()
			}
			if asset, ok := strings.CutPrefix(url, prefix); ok && safeSegment(asset) {
				continue
			}
			if x.name == "artifact.url" && c.onHomepage(url) {
				if c.m.Signing == nil {
					c.add(x.name, "fuera de la forja: solo se admite con signing fijado")
					break
				}
				continue
			}
			c.add(x.name, "fuera de los releases de %s", c.m.Upstream)
			break
		}
	}
}

// onHomepage indica si url está en el dominio de homepage (o un subdominio),
// cuando homepage no es la propia forja.
func (c *checker) onHomepage(url string) bool {
	h := homepageHost(c.m.Homepage)
	if h == "" || h == "github.com" || h == "codeberg.org" {
		return false
	}
	u := hostOf(url)
	return u == h || strings.HasSuffix(u, "."+h)
}

// sourceURL exige que source.url sea un asset de un release o el tarball del
// tag de https://github.com/<upstream>/ (constitución III, nivel 2).
func (c *checker) sourceURL() {
	url, err := c.m.RenderURL(c.m.Source.URL, "")
	if err != nil {
		return // ya informado en templates()
	}
	tag, _ := c.m.RenderedTag()
	base := "https://github.com/" + c.m.Upstream + "/"
	if asset, ok := strings.CutPrefix(url, base+"releases/download/"+tag+"/"); ok && safeSegment(asset) {
		return
	}
	if url == base+"archive/refs/tags/"+tag+".tar.gz" && c.m.Source.Format == "tar.gz" {
		return
	}
	// El dominio de releases propio de upstream (el de homepage) solo vale con
	// la firma de upstream fijada (specs/009, data-model §1).
	if h := homepageHost(c.m.Homepage); h != "" && h != "github.com" && (hostOf(url) == h || strings.HasSuffix(hostOf(url), "."+h)) {
		if c.m.Signing == nil {
			c.add("source.url", "fuera de GitHub: solo se admite con signing fijado")
		}
		return
	}
	c.add("source.url", "fuera de los releases y tags de %s", c.m.Upstream)
}

// homepageHost es el dominio de homepage sin "www.".
func homepageHost(u string) string {
	return strings.TrimPrefix(hostOf(u), "www.")
}

// hostOf extrae el host de una URL https.
func hostOf(u string) string {
	rest, ok := strings.CutPrefix(u, "https://")
	if !ok {
		return ""
	}
	h, _, _ := strings.Cut(rest, "/")
	return strings.ToLower(h)
}

// phase009 son las reglas de la fase 009 (specs/009-hosted-hardened-builds,
// data-model §1): arquitecturas excluidas, firma de upstream, toolchain,
// dependencias y archivos extra del tarball.
func (c *checker) phase009() {
	m := c.m
	if len(m.Exclude.Arches) > 0 {
		for a := range m.Exclude.Arches {
			if !slices.Contains(c.cfg.Arches, a) {
				c.add("exclude.arches."+a, "arquitectura no soportada")
			}
		}
		if len(m.Arches(c.cfg.Arches)) == 0 {
			c.add("exclude.arches", "debe quedar al menos una arquitectura")
		}
	}
	if m.Signing != nil {
		c.signingURL("signing", m.Signing, m.Upstream)
	}
	if t := m.Toolchain; t != nil {
		for _, arch := range c.cfg.Arches {
			if _, err := t.RenderURL(t.URL, arch); err != nil {
				c.add("toolchain.url", "%v", err)
				break
			}
		}
		if t.Signing != nil && hostOf(t.Signing.URL()) != hostOf(t.URL) {
			c.add("toolchain.signing", "la firma debe venir del mismo sitio que el toolchain (%s)", hostOf(t.URL))
		}
		if t.Signing != nil && t.Signing.GPG != nil && hasDotDot(t.Signing.GPG.KeyFile) {
			c.add("toolchain.signing.gpg.key_file", "ruta inválida")
		}
	}
	if d := m.Deps; d != nil {
		if m.Toolchain == nil {
			c.add("deps", "requiere toolchain")
		}
		if d.Manager == "go" {
			if m.Toolchain != nil && m.Toolchain.Name != "go" {
				c.add("deps.manager", "con manager go, toolchain.name debe ser go (es %s)", m.Toolchain.Name)
			}
			if len(d.Skip) > 0 {
				c.add("deps.skip", "no aplica con manager go (el conjunto vendorizado ya es el mínimo)")
			}
			if len(d.ExcludePaths) > 0 {
				c.add("deps.exclude_paths", "no aplica con manager go (el conjunto vendorizado ya es el mínimo)")
			}
		}
		if d.Manager == "cargo" {
			if m.Toolchain != nil && m.Toolchain.Name != "rust" {
				c.add("deps.manager", "con manager cargo, toolchain.name debe ser rust (es %s)", m.Toolchain.Name)
			}
			if len(d.Skip) > 0 {
				c.add("deps.skip", "no aplica con manager cargo (usa deps.remove para quitar archivos)")
			}
			if len(d.ExcludePaths) > 0 {
				c.add("deps.exclude_paths", "no aplica con manager cargo (usa deps.remove para quitar archivos)")
			}
		} else {
			if len(d.Builds) > 0 {
				c.add("deps.builds", "solo aplica con manager cargo")
			}
			if len(d.Remove) > 0 {
				c.add("deps.remove", "solo aplica con manager cargo")
			}
		}
		for i, p := range m.Deps.ExcludePaths {
			if path.IsAbs(p) || hasDotDot(p) {
				c.add(fmt.Sprintf("deps.exclude_paths[%d]", i), "ruta inválida %q", p)
			}
		}
	}
	c.phase014()
	seen := map[string]bool{}
	for i, f := range m.Source.ExtraFiles {
		at := fmt.Sprintf("source.extra_files[%d].path", i)
		switch {
		case path.IsAbs(f.Path) || hasDotDot(f.Path) || strings.Contains(f.Path, "\\"):
			c.add(at, "ruta inválida %q (relativa al árbol del fuente, sin \"..\")", f.Path)
		case IsGlob(f.Path):
			c.add(at, "sin comodines: cada archivo por su ruta exacta")
		case seen[f.Path]:
			c.add(at, "%s repetido", f.Path)
		}
		seen[f.Path] = true
	}
}

// signingURL exige que la firma venga del mismo origen que lo firmado: los
// releases del tag en GitHub o, en nivel 2, el sitio de releases de upstream.
func (c *checker) signingURL(field string, s *Signing, upstream string) {
	tmpl := s.URL()
	vars := Vars{"version": c.m.Version, "arch": "x"}
	if tag, err := c.m.RenderedTag(); err == nil {
		vars["tag"] = tag
	}
	url, err := Render(tmpl, vars)
	if err != nil {
		c.add(field, "%v", err)
		return
	}
	if strings.HasPrefix(url, c.m.ReleasePrefix(vars["tag"])) {
		return
	}
	if c.m.Level2() && hostOf(url) == hostOf(mustRender(c.m, c.m.Source.URL)) {
		return
	}
	// Nivel 1: la firma MAY salir del sitio de descargas de upstream (el
	// dominio de homepage), como el artefacto.
	if !c.m.Level2() && c.onHomepage(url) {
		return
	}
	c.add(field, "la firma debe venir del release de %s o del mismo sitio que el fuente", upstream)
	if s.GPG != nil && hasDotDot(s.GPG.KeyFile) {
		c.add(field+".gpg.key_file", "ruta inválida")
	}
}

func mustRender(m *Manifest, tmpl string) string {
	u, _ := m.RenderURL(tmpl, "")
	return u
}

// levelFields rechaza los campos del otro nivel: en nivel 2 la carpeta
// debian/ sustituye a artifact, install y compañía; en nivel 1 no hay código
// fuente que compilar (specs/008-source-builds, data-model §1).
func (c *checker) levelFields() {
	m := c.m
	type f struct {
		name string
		set  bool
	}
	var fs []f
	if m.Level2() {
		fs = []f{{"arch_map", len(m.ArchMap) > 0}, {"artifact", m.Artifact != (Artifact{})},
			{"checksums", m.Checksums != nil}, {"install", len(m.Install) > 0},
			{"completions", len(m.Completions.List()) > 0}, {"man", len(m.Man) > 0}}
		for _, x := range fs {
			if x.set {
				c.add(x.name, "no se admite en nivel 2 (lo describe la carpeta debian/)")
			}
		}
		return
	}
	fs = []f{{"justification", m.Justification != ""},
		{"source", m.Source.URL != "" || m.Source.Format != "" || len(m.Source.ExtraFiles) > 0},
		{"build", m.BuildOpts != (BuildOpts{})}, {"toolchain", m.Toolchain != nil}, {"deps", m.Deps != nil}}
	for _, x := range fs {
		if x.set {
			c.add(x.name, "solo se admite en nivel 2")
		}
	}
}

// level2 son las reglas del nivel 2 que dependen de la configuración
// (specs/008-source-builds, data-model §1).
func (c *checker) level2() {
	if c.m.License.File.Archive != "" && c.m.Source.Format != "tar.gz" {
		c.add("license.file.archive", "con source.format %s usa license.file.repo (solo se lee dentro de tar.gz)", c.m.Source.Format)
	}
	if c.m.BuildOpts.Tmpfs == "" {
		return
	}
	got, err := config.ParseSize(c.m.BuildOpts.Tmpfs)
	if err != nil {
		c.add("build.tmpfs", "%v", err)
		return
	}
	max, _ := config.ParseSize(c.cfg.Level2.TmpfsMaxOrDefault())
	if got > max {
		c.add("build.tmpfs", "%s supera level2.tmpfs_max (%s)", c.m.BuildOpts.Tmpfs, c.cfg.Level2.TmpfsMaxOrDefault())
	}
}

// paths exige rutas relativas sin ".." dentro del artefacto y destinos limpios.
func (c *checker) paths() {
	rel := func(name, p string) {
		if p == "" {
			return
		}
		if path.IsAbs(p) || strings.Contains(p, "\\") || hasDotDot(p) {
			c.add(name, "ruta inválida %q (debe ser relativa y sin \"..\")", p)
		}
	}
	m := c.m
	rel("license.file.archive", m.License.File.Archive)
	rel("license.file.repo", m.License.File.Repo)
	for i, it := range m.Install {
		rel(fmt.Sprintf("install[%d].src", i), it.Src)
		if hasDotDot(it.Dst) || strings.Contains(it.Dst, "//") {
			c.add(fmt.Sprintf("install[%d].dst", i), "ruta inválida %q", it.Dst)
		}
		if IsDirSrc(it.Src) {
			// Un directorio se instala entero: su destino es un directorio,
			// sin globs y sin un modo común para todos sus archivos.
			switch {
			case IsGlob(it.Src):
				c.add(fmt.Sprintf("install[%d].src", i), "un directorio (termina en \"/\") no admite globs: %q", it.Src)
			case !strings.HasSuffix(it.Dst, "/"):
				c.add(fmt.Sprintf("install[%d].dst", i), "src es un directorio: dst debe terminar en \"/\"")
			case it.Mode != "":
				c.add(fmt.Sprintf("install[%d].mode", i), "src es un directorio: cada archivo conserva su modo")
			}
		}
		for j, x := range it.Exclude {
			at := fmt.Sprintf("install[%d].exclude[%d]", i, j)
			switch {
			case !IsDirSrc(it.Src):
				c.add(at, "exclude solo vale cuando src es un directorio (termina en \"/\")")
			case x.Path == "" || path.IsAbs(x.Path) || hasDotDot(x.Path) || IsGlob(x.Path) || strings.Contains(x.Path, "//"):
				c.add(at+".path", "ruta inválida %q (relativa al directorio src, sin \"..\" ni globs)", x.Path)
			case strings.TrimSpace(x.Reason) == "":
				c.add(at+".reason", "falta el motivo")
			}
		}
	}
	for _, sc := range m.Completions.List() {
		rel("completions."+sc.Shell+".file", sc.File)
	}
	for i, g := range m.Man {
		rel(manField(i, g), g.File)
		if g.Name == "" {
			continue
		}
		switch {
		case IsGlob(g.File):
			c.add(fmt.Sprintf("man[%d].file", i), "con name debe ser un archivo concreto, no un glob")
		case !manName.MatchString(g.Name):
			c.add(fmt.Sprintf("man[%d].name", i), "%q no es un nombre de man page (p. ej. fdfind.1)", g.Name)
		}
	}
	if cmd := m.Completions.Command; cmd != "" {
		switch {
		case len(m.Completions.List()) == 0:
			c.add("completions.command", "sin completions declaradas")
		case !commandName.MatchString(cmd):
			c.add("completions.command", "%q no es un nombre de comando válido", cmd)
		}
	}
	for i, o := range m.LintianOverrides {
		if hasDotDot(o.Path) {
			c.add(fmt.Sprintf("lintian_overrides[%d].path", i), "ruta inválida %q", o.Path)
		}
	}
}

var (
	manName     = regexp.MustCompile(`^[a-z0-9][a-z0-9+._-]*\.[1-9][a-z]*$`)
	commandName = regexp.MustCompile(`^[a-z0-9][a-z0-9+._-]*$`)
)

// manField es el nombre del campo de una entrada de man en los errores.
func manField(i int, g ManPage) string {
	if g.Name != "" {
		return fmt.Sprintf("man[%d].file", i)
	}
	return fmt.Sprintf("man[%d]", i)
}

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

var article = regexp.MustCompile(`(?i)^(a|an|the)\s`)

func (c *checker) summary() {
	if article.MatchString(c.m.Summary) {
		c.add("summary", "no debe empezar con artículo")
	}
}

func (c *checker) excludes() {
	keys := make([]string, 0, len(c.m.Exclude.Suites))
	for k := range c.m.Exclude.Suites {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, s := range keys {
		if _, ok := c.cfg.Suite(s); !ok {
			c.add("exclude.suites."+s, "suite no soportada")
		}
	}
}

func (c *checker) overrides() {
	for i, o := range c.m.LintianOverrides {
		if !c.cfg.Lintian.Overridable(o.Tag) {
			c.add(fmt.Sprintf("lintian_overrides[%d].tag", i), "%q no se puede silenciar", o.Tag)
		}
	}
	for i, fp := range c.m.LintianFalsePositives {
		if !c.cfg.Lintian.FalsePositiveAllowed(fp.Tag) {
			c.add(fmt.Sprintf("lintian_false_positives[%d].tag", i),
				"%q no admite la excepción de falso positivo (lintian.false_positive_tags)", fp.Tag)
		}
	}
	seen := map[string]bool{}
	for i, e := range c.m.EmbeddedLibraries {
		field := fmt.Sprintf("embedded_libraries[%d]", i)
		if c.m.Level != 1 {
			c.add(field, "solo en nivel 1: en nivel 2 se enlaza la biblioteca del sistema (constitución VII)")
		}
		if _, ok := c.cfg.Lintian.EmbeddedPattern(e.Library); !ok {
			c.add(field+".library", "%q no admite la excepción de biblioteca embebida (lintian.embedded_libraries)", e.Library)
		}
		if !strings.HasPrefix(e.Path, "/") || strings.HasSuffix(e.Path, "/") {
			c.add(field+".path", "debe ser la ruta absoluta de un archivo del paquete")
		}
		key := e.Library + " " + e.Path
		if seen[key] {
			c.add(field, "%s en %s está declarada dos veces", e.Library, e.Path)
		}
		seen[key] = true
	}
}

// destinations exige destinos literales únicos; los que salen de globs se
// comprueban al ensamblar.
func (c *checker) destinations() {
	reported := map[string]bool{}
	for _, arch := range c.cfg.Arches {
		vars, err := c.m.SrcVars(arch)
		if err != nil {
			return
		}
		dsts := map[string]bool{}
		for i, it := range c.m.Install {
			src, err := Render(it.Src, vars)
			if err != nil || IsGlob(src) || IsDirSrc(src) {
				continue
			}
			dst := InstallDst(it.Dst, src)
			if dsts[dst] && !reported[dst] {
				c.add(fmt.Sprintf("install[%d].dst", i), "%s duplicado", dst)
				reported[dst] = true
			}
			dsts[dst] = true
		}
	}
}

// IsGlob indica si una ruta tiene metacaracteres de glob.
func IsGlob(p string) bool { return strings.ContainsAny(p, "*?[") }

// IsDirSrc indica que install[].src es un directorio del artefacto (termina
// en "/"): se instala entero, con su estructura, bajo dst.
func IsDirSrc(p string) bool { return strings.HasSuffix(p, "/") }

// InstallDst es la ruta final: si dst termina en "/", se conserva el nombre
// de origen.
func InstallDst(dst, src string) string {
	if strings.HasSuffix(dst, "/") {
		return dst + path.Base(src)
	}
	return dst
}

const shellMeta = ";|&$`<>()'\"\\\n"

// commands: test.command y completions.*.generate se ejecutan sin shell.
func (c *checker) commands() {
	check := func(name, cmd string) {
		if strings.ContainsAny(cmd, shellMeta) {
			c.add(name, "no se admiten metacaracteres de shell (la orden se ejecuta sin shell)")
		}
	}
	check("test.command", c.m.Test.Command)
	for _, sc := range c.m.Completions.List() {
		check("completions."+sc.Shell+".generate", sc.Generate)
	}
}

// revision: si la versión es nueva y el lockfile tiene otras, N vuelve a 1
// (constitución VI).
func (c *checker) revision(lk *lock.File) {
	if _, ok := lk.Versions[c.m.Version]; ok || len(lk.Versions) == 0 {
		return
	}
	if c.m.Revision != 1 {
		c.add("revision", "debe ser 1 para una versión upstream nueva")
	}
}

// Validate es la validación completa de `debfactory validate`: schema, reglas
// semánticas y regla de revision con el lockfile del paquete.
func Validate(root string, cfg *config.Config, name string) (*Manifest, error) {
	m, err := Load(root, name)
	if err != nil {
		return nil, err
	}
	lk, err := lock.Read(root, m.Name)
	if err != nil {
		return nil, &report.Error{Package: m.Name, Version: m.Version, Stage: report.Validate, Cause: err.Error()}
	}
	if err := Check(m, cfg, lk); err != nil {
		return nil, err
	}
	if m.Level2() {
		if err := CheckDebianDir(root, m); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// licenseExceptions valida las excepciones de licencia del paquete
// (constitución IV, 1.12.0): cada licencia en allowed o exception_only, una
// sola excepción por dependencia, rutas relativas sin "..", y las de
// dependencias solo en paquetes con deps.
func (c *checker) licenseExceptions() {
	m := c.m
	seen := map[string]bool{}
	for i, x := range m.LicenseExceptions {
		at := fmt.Sprintf("license_exceptions[%d]", i)
		if seen[x.Dependency] {
			c.add(at+".dependency", "hay más de una excepción para %q", x.Dependency)
		}
		seen[x.Dependency] = true
		if x.Dependency == "" && (x.File != "" || x.RepoFile != "") {
			c.add(at, "una excepción del propio paquete solo lleva licenses y reason")
		}
		if x.Dependency != "" && m.Deps == nil {
			c.add(at+".dependency", "el paquete no declara deps")
		}
		if m.Deps != nil {
			if _, skipped := m.Deps.Skip[x.Dependency]; skipped && x.Dependency != "" {
				c.add(at+".dependency", "%q está en deps.skip: no va en el fuente", x.Dependency)
			}
		}
		if x.File != "" && x.RepoFile != "" {
			c.add(at, "file y repo_file son excluyentes")
		}
		for _, f := range []struct{ name, v string }{{"file", x.File}, {"repo_file", x.RepoFile}} {
			if f.v != "" && (path.IsAbs(f.v) || slices.Contains(strings.Split(f.v, "/"), "..")) {
				c.add(at+"."+f.name, "ruta relativa sin \"..\": %q", f.v)
			}
		}
		for _, id := range x.Licenses {
			if !c.cfg.LicenseExceptable(id) {
				c.add(at+".licenses", "%s no está en allowed ni en exception_only de %s", id, config.LicensesFile)
			}
		}
	}
}

// phase014 son las reglas de Rust (specs/014-rust-source-builds, data-model
// §Manifiesto): componentes del toolchain, compilaciones de cargo, archivos
// quitados de los crates y archivos regenerados del fuente.
func (c *checker) phase014() {
	m := c.m
	cargo := m.Deps != nil && m.Deps.Manager == "cargo"
	if len(m.Regenerated) > 0 && !cargo {
		c.add("regenerated", "en esta fase solo aplica con deps.manager cargo")
	}
	if t := m.Toolchain; t != nil && len(t.Components) > 0 {
		if t.Name != "rust" {
			c.add("toolchain.components", "solo aplica al toolchain rust")
		}
		gpg := t.Signing != nil && t.Signing.GPG != nil
		for i, x := range t.Components {
			at := fmt.Sprintf("toolchain.components[%d]", i)
			for _, f := range []struct{ name, tmpl string }{{"url", x.URL}, {"signature", x.Signature}} {
				if f.tmpl == "" {
					continue
				}
				if strings.Contains(f.tmpl, "{{arch}}") {
					c.add(at+"."+f.name, "sin {{arch}}: un componente es el mismo para todas las arquitecturas")
					continue
				}
				if _, err := t.ComponentURL(f.tmpl); err != nil {
					c.add(at+"."+f.name, "%v", err)
					continue
				}
				if hostOf(f.tmpl) != hostOf(t.URL) {
					c.add(at+"."+f.name, "debe venir del mismo sitio que el toolchain (%s)", hostOf(t.URL))
				}
			}
			if gpg && x.Signature == "" {
				c.add(at+".signature", "obligatoria: el toolchain se firma con gpg")
			}
		}
	}
	if !cargo {
		return
	}
	names := map[string]bool{}
	for i, b := range m.Deps.Builds {
		if names[b.Name] {
			c.add(fmt.Sprintf("deps.builds[%d].name", i), "%s repetido", b.Name)
		}
		names[b.Name] = true
		for _, tgt := range b.Targets {
			if !m.Toolchain.HasStd(tgt) {
				c.add(fmt.Sprintf("deps.builds[%d].targets", i), "%s necesita rust-std-%s en toolchain.components", tgt, tgt)
			}
		}
	}
	for i, x := range m.Deps.Remove {
		// <directorio del crate>/<ruta>: al menos dos partes.
		dir, rest, _ := strings.Cut(strings.TrimSuffix(x.Path, "/"), "/")
		if badRelPath(x.Path) || dir == "" || rest == "" {
			c.add(fmt.Sprintf("deps.remove[%d].path", i), "ruta inválida %q (<directorio del crate>/<ruta>, sin \"..\" ni comodines)", x.Path)
		}
	}
	for i, x := range m.Regenerated {
		if badRelPath(x.Path) || strings.HasPrefix(x.Path, "debian/") || strings.HasPrefix(x.Path, "vendor/") {
			c.add(fmt.Sprintf("regenerated[%d].path", i), "ruta inválida %q (relativa a la raíz del fuente, sin \"..\", comodines, debian/ ni vendor/)", x.Path)
		}
	}
}

// badRelPath: ruta absoluta, con "..", comodines o barras invertidas.
func badRelPath(p string) bool {
	return p == "" || path.IsAbs(p) || hasDotDot(p) || IsGlob(p) || strings.Contains(p, "\\") || strings.Contains(p, "//")
}
