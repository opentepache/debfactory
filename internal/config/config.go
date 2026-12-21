// Package config carga y valida la configuración compartida de config/
// (contracts/config.md): config/debfactory.yaml y config/licenses.yaml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"debfactory/internal/report"
)

// Rutas relativas a la raíz del repositorio.
const (
	MainFile     = "config/debfactory.yaml"
	LicensesFile = "config/licenses.yaml"
)

// Config son los datos comunes a todos los paquetes (FR-009).
type Config struct {
	Schema           int               `yaml:"schema"`
	Maintainer       string            `yaml:"maintainer"`
	Arches           []string          `yaml:"arches"`
	Suites           Suites            `yaml:"suites"`
	Lintian          Lintian           `yaml:"lintian"`
	ELFDependencies  map[string]string `yaml:"elf_dependencies"`
	CommunityRepos   []Repo            `yaml:"community_repos"`
	CompletionsImage string            `yaml:"completions_image"`
	Repo             RepoConfig        `yaml:"repo"`
	CI               CI                `yaml:"ci"`
	Watch            Watch             `yaml:"watch"`
	Site             Site              `yaml:"site"`
	Level2           Level2            `yaml:"level2"`

	// Licenses es la allowlist de config/licenses.yaml (constitución IV).
	Licenses []string `yaml:"-"`
	// ExceptionOnly son licencias libres (OSI o FSF) que solo valen con una
	// excepción del manifiesto de un paquete (exception_only; constitución IV).
	ExceptionOnly []string `yaml:"-"`
}

// Suite es una distribución soportada.
type Suite struct {
	Name         string
	Image        string
	Level2Suffix string
	// Descripción de la suite (specs/007-configurable-suites, data-model §1):
	// nada en la herramienta lista suites por su nombre.
	Distro   string // debian | ubuntu
	Label    string // nombre legible: "Debian 14 (testing)"
	Version  string // versión corta: "14", "24.04"
	Catchall bool   // recibe cualquier versión de su distribución que no coincida con otra
}

// Distros son las distribuciones que admite la constitución (v1.8.0, alcance).
var Distros = []string{"debian", "ubuntu"}

var suiteNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Suites conserva el orden del YAML, que es el orden del informe de pruebas.
type Suites []Suite

// Lintian configura la etapa lintian.
type Lintian struct {
	Image                 string   `yaml:"image"`
	FailOn                string   `yaml:"fail_on"`
	NeverOverridePatterns []string `yaml:"never_override_patterns"`
	// FalsePositiveTags son las etiquetas de seguridad que un manifiesto MAY
	// silenciar como falso positivo verificado, con ruta, motivo y evidencia
	// (constitución 1.13.0, principio VII). Nunca de licencia ni copyright.
	FalsePositiveTags []string `yaml:"false_positive_tags"`
	// EmbeddedLibraries son las bibliotecas que un manifiesto de nivel 1 MAY
	// declarar como copia embebida real (constitución 1.16.0, principio VII),
	// con el patrón que extrae su versión del binario: un grupo de captura.
	EmbeddedLibraries map[string]string `yaml:"embedded_libraries"`
	// Timeout de una ejecución de lintian; 0 = 30 minutos. Al superarlo,
	// falla cerrado (specs/009: un XML malicioso del fuente lo colgaba).
	Timeout Duration `yaml:"timeout"`

	neverOverride []*regexp.Regexp
	embedded      map[string]*regexp.Regexp
}

// EmbeddedPattern devuelve el patrón de versión de una biblioteca que admite
// la excepción de biblioteca embebida declarada (lintian.embedded_libraries).
func (l *Lintian) EmbeddedPattern(library string) (*regexp.Regexp, bool) {
	re, ok := l.embedded[library]
	return re, ok
}

// licenseTag reconoce las etiquetas de licencia o copyright, que nunca admiten
// la excepción de falso positivo (constitución VII).
var licenseTag = regexp.MustCompile(`^(copyright|license|dep5|missing-license|no-copyright)`)

// FalsePositiveAllowed indica si la etiqueta admite la excepción de falso
// positivo verificado (lintian.false_positive_tags).
func (l *Lintian) FalsePositiveAllowed(tag string) bool {
	return slices.Contains(l.FalsePositiveTags, tag)
}

// TimeoutOrDefault devuelve lintian.timeout o 30 minutos.
func (l Lintian) TimeoutOrDefault() time.Duration {
	if l.Timeout > 0 {
		return time.Duration(l.Timeout)
	}
	return 30 * time.Minute
}

// Repo es un repositorio APT comunitario conocido (constitución V).
type Repo struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

// RepoConfig es la sección repo: el repositorio APT publicado
// (specs/002-signed-apt-repo/contracts/config.md).
type RepoConfig struct {
	URL          string                 `yaml:"url"`
	Origin       string                 `yaml:"origin"`
	Label        string                 `yaml:"label"`
	Component    string                 `yaml:"component"`
	Keep         int                    `yaml:"keep"`
	Signing      Signing                `yaml:"signing"`
	Validity     Validity               `yaml:"validity"`
	Destinations map[string]Destination `yaml:"destinations"`
	CacheControl CacheControl           `yaml:"cache_control"`
}

// Signing identifica la llave del repositorio. Los fingerprints son públicos;
// la parte secreta vive fuera del repositorio git.
type Signing struct {
	Masters  []string `yaml:"masters"`
	Subkey   string   `yaml:"subkey"`
	WarnDays int      `yaml:"warn_days"`
}

// Validity es la caducidad de los índices firmados (Valid-Until, FR-030 de
// la fase 003).
type Validity struct {
	Days     int `yaml:"days"`
	WarnDays int `yaml:"warn_days"`
}

// CI es la configuración del pipeline (specs/003-ci-pipeline/contracts/config.md).
type CI struct {
	Repository    string   `yaml:"repository"`
	Destination   string   `yaml:"destination"`
	StateBranch   string   `yaml:"state_branch"`
	StatePRMaxAge Duration `yaml:"state_pr_max_age"`
	FailureLabel  string   `yaml:"failure_label"`
	Labels        CILabels `yaml:"labels"`
	// CodePaths: un cambio en alguno valida todos los manifiestos y da un
	// aviso; comparar lo publicado solo lo pide la etiqueta (specs/012, D5).
	CodePaths []string `yaml:"code_paths"`
	// ToolRepository es el repositorio de la herramienta, solo para el
	// enlace de diferencias al subir debfactory.version (004 research D6).
	ToolRepository string `yaml:"tool_repository"`
}

// Watch configura el detector de versiones upstream
// (specs/005-upstream-release-watch, data-model.md §2). Todos los campos son
// opcionales; los métodos devuelven el valor por defecto si faltan.
type Watch struct {
	Interval Duration  `yaml:"interval"` // entre ciclos; mínimo 1h; 24h
	Cooldown *Duration `yaml:"cooldown"` // espera desde el release; global; 48h
	// SecurityCooldown es la espera de una versión que corrige un aviso de
	// seguridad publicado (specs/016-security-cooldown, FR-004); 6h.
	SecurityCooldown *Duration `yaml:"security_cooldown"`
	RateReserve      *int      `yaml:"rate_reserve"`  // peticiones que el ciclo deja sin usar; 500
	BranchPrefix     string    `yaml:"branch_prefix"` // ramas del detector; debfactory/update/
}

// Level2 configura la compilación de paquetes de nivel 2
// (specs/008-source-builds, data-model §4). Todos los campos son opcionales.
type Level2 struct {
	Jobs     int      `yaml:"jobs"`      // compilaciones simultáneas; 3
	Tmpfs    string   `yaml:"tmpfs"`     // tmpfs por compilación; 6g
	TmpfsMax string   `yaml:"tmpfs_max"` // límite de build.tmpfs de un manifiesto; 12g
	Timeout  Duration `yaml:"timeout"`   // por compilación; 90m (specs/009)
	// ParallelVariants compila las dos variantes de cada combinación a la
	// vez (doble de memoria; ghostty usa ~12 GB por compilación).
	ParallelVariants bool `yaml:"parallel_variants"`
}

// TimeoutOrDefault devuelve level2.timeout o 90 minutos.
func (l Level2) TimeoutOrDefault() time.Duration {
	if l.Timeout > 0 {
		return time.Duration(l.Timeout)
	}
	return 90 * time.Minute
}

// Valores por defecto y límite del bloque level2 (research D2: 31 GB de RAM).
const (
	DefaultLevel2Jobs     = 3
	DefaultLevel2Tmpfs    = "6g"
	DefaultLevel2TmpfsMax = "12g"
	Level2TmpfsBudget     = 18 << 30 // jobs × tmpfs; lo vigila ci doctor
)

// JobsOrDefault devuelve level2.jobs o su valor por defecto.
func (l Level2) JobsOrDefault() int {
	if l.Jobs > 0 {
		return l.Jobs
	}
	return DefaultLevel2Jobs
}

// TmpfsOrDefault devuelve level2.tmpfs o su valor por defecto.
func (l Level2) TmpfsOrDefault() string {
	if l.Tmpfs != "" {
		return l.Tmpfs
	}
	return DefaultLevel2Tmpfs
}

// TmpfsMaxOrDefault devuelve level2.tmpfs_max o su valor por defecto.
func (l Level2) TmpfsMaxOrDefault() string {
	if l.TmpfsMax != "" {
		return l.TmpfsMax
	}
	return DefaultLevel2TmpfsMax
}

var sizeRe = regexp.MustCompile(`^([1-9][0-9]*)([mg])$`)

// ParseSize convierte un tamaño como "6g" o "512m" a bytes.
func ParseSize(s string) (int64, error) {
	m := sizeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("%q no es un tamaño (p. ej. 6g o 512m)", s)
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, err
	}
	if m[2] == "g" {
		return n << 30, nil
	}
	return n << 20, nil
}

func (l Level2) validate() error {
	if l.Jobs < 0 {
		return errors.New("level2.jobs: debe ser al menos 1")
	}
	tmpfs, err := ParseSize(l.TmpfsOrDefault())
	if err != nil {
		return fmt.Errorf("level2.tmpfs: %v", err)
	}
	max, err := ParseSize(l.TmpfsMaxOrDefault())
	if err != nil {
		return fmt.Errorf("level2.tmpfs_max: %v", err)
	}
	if tmpfs > max {
		return fmt.Errorf("level2.tmpfs: %s supera level2.tmpfs_max (%s)", l.TmpfsOrDefault(), l.TmpfsMaxOrDefault())
	}
	return nil
}

// Valores por defecto del bloque watch.
const (
	DefaultWatchInterval = 24 * time.Hour
	DefaultWatchCooldown = 48 * time.Hour
	// DefaultWatchSecurityCooldown es la espera de seguridad por defecto
	// (specs/016, FR-004).
	DefaultWatchSecurityCooldown = 6 * time.Hour
	DefaultRateReserve           = 500
	DefaultBranchPrefix          = "debfactory/update/"
)

// IntervalDuration es watch.interval.
func (w Watch) IntervalDuration() time.Duration {
	if w.Interval == 0 {
		return DefaultWatchInterval
	}
	return time.Duration(w.Interval)
}

// CooldownDuration es watch.cooldown (0h es un valor válido).
func (w Watch) CooldownDuration() time.Duration {
	if w.Cooldown == nil {
		return DefaultWatchCooldown
	}
	return time.Duration(*w.Cooldown)
}

// SecurityCooldownDuration es watch.security_cooldown. Sin valor, vale 6h
// recortado a la espera normal (specs/016, FR-004).
func (w Watch) SecurityCooldownDuration() time.Duration {
	if w.SecurityCooldown == nil {
		return min(DefaultWatchSecurityCooldown, w.CooldownDuration())
	}
	return time.Duration(*w.SecurityCooldown)
}

// Reserve es watch.rate_reserve.
func (w Watch) Reserve() int {
	if w.RateReserve == nil {
		return DefaultRateReserve
	}
	return *w.RateReserve
}

// Prefix es watch.branch_prefix.
func (w Watch) Prefix() string {
	if w.BranchPrefix == "" {
		return DefaultBranchPrefix
	}
	return w.BranchPrefix
}

var branchPrefixRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*/$`)

func (w Watch) validate(stateBranch string) error {
	if w.Interval != 0 && time.Duration(w.Interval) < time.Hour {
		return errors.New("watch.interval: mínimo 1h")
	}
	if w.Cooldown != nil && *w.Cooldown < 0 {
		return errors.New("watch.cooldown: no puede ser negativo")
	}
	if w.SecurityCooldown != nil {
		if *w.SecurityCooldown < 0 {
			return errors.New("watch.security_cooldown: no puede ser negativo")
		}
		if sc, c := time.Duration(*w.SecurityCooldown), w.CooldownDuration(); sc > c {
			return fmt.Errorf("watch.security_cooldown (%s) no puede ser mayor que watch.cooldown (%s)", shortDuration(sc), shortDuration(c))
		}
	}
	if w.RateReserve != nil && *w.RateReserve < 0 {
		return errors.New("watch.rate_reserve: no puede ser negativo")
	}
	p := w.Prefix()
	if !branchPrefixRe.MatchString(p) || strings.Contains(p, "..") || strings.HasSuffix(p, ".lock/") {
		return fmt.Errorf("watch.branch_prefix: %q no es un prefijo de rama válido (termina en /)", p)
	}
	if strings.HasPrefix(stateBranch+"/", p) || p == "main/" {
		return fmt.Errorf("watch.branch_prefix: %q choca con main o con ci.state_branch", p)
	}
	return nil
}

// Site configura el sitio web del repositorio (specs/006-repo-website,
// contracts/config.md). La URL, las suites y las llaves salen de repo.
type Site struct {
	Enabled bool   `yaml:"enabled"` // genera y sube el sitio en cada publicación
	Name    string `yaml:"name"`    // nombre que muestra el sitio
	// App es opentepache-site instalado en la PC (specs/011-site-app,
	// contracts/cli.md): el paso site la ejecuta. Obligatorio con Enabled.
	App string `yaml:"app"`
	// Derivatives son las distribuciones derivadas que usan los paquetes de
	// una suite soportada: el sitio las nombra; no se compilan ni se prueban
	// aparte (specs/015-site-catalog, data-model §2). En el orden del sitio.
	Derivatives []Derivative `yaml:"derivatives"`
}

// Derivative es una distribución derivada y la suite en la que se basa.
type Derivative struct {
	Name    string `yaml:"name"`    // Linux Mint
	Version string `yaml:"version"` // 22
	Suite   string `yaml:"suite"`   // noble
}

func (s Site) validate(r *RepoConfig, suites Suites) error {
	if strings.ContainsAny(s.Name, "\r\n") {
		return errors.New("site.name: debe ser una sola línea")
	}
	if s.App != "" && (!filepath.IsAbs(s.App) || filepath.Clean(s.App) != s.App) {
		return errors.New("site.app: debe ser una ruta absoluta")
	}
	seen := map[string]bool{}
	for i, d := range s.Derivatives {
		switch {
		case strings.TrimSpace(d.Name) == "" || strings.TrimSpace(d.Version) == "":
			return fmt.Errorf("site.derivatives[%d]: name y version son obligatorios", i)
		case strings.ContainsAny(d.Name+d.Version, "\r\n"):
			return fmt.Errorf("site.derivatives[%d]: name y version deben ser de una sola línea", i)
		case !slices.ContainsFunc(suites, func(x Suite) bool { return x.Name == d.Suite }):
			return fmt.Errorf("site.derivatives[%d]: la suite %q no está en suites", i, d.Suite)
		case seen[d.Name+" "+d.Version]:
			return fmt.Errorf("site.derivatives[%d]: %s %s está repetida", i, d.Name, d.Version)
		}
		seen[d.Name+" "+d.Version] = true
	}
	if !s.Enabled {
		return nil
	}
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("site.name: obligatorio si site.enabled")
	}
	if r.URL == "" {
		return errors.New("site.enabled exige repo.url")
	}
	if s.App == "" {
		return errors.New("site.app: obligatorio si site.enabled (opentepache-site instalado con just site-install)")
	}
	return nil
}

// CILabels son las etiquetas de los runners de cada nivel de confianza y la
// etiqueta de PR que fuerza la reconstrucción completa (specs/010, D4).
type CILabels struct {
	CI  string `yaml:"ci"`
	Pub string `yaml:"pub"`
	// RebuildAll es la etiqueta de PR que obliga a reconstruir y comparar
	// todo lo publicado (por defecto rebuild-all).
	RebuildAll string `yaml:"rebuild_all"`
	// Security es la etiqueta de los PR del detector que proponen una
	// versión de seguridad (specs/016, FR-009); por defecto security.
	Security string `yaml:"security"`
}

// Duration acepta los sufijos de time.ParseDuration y además "d" (días).
type Duration time.Duration

// shortDuration escribe 72h en lugar de 72h0m0s.
func shortDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return d.String()
}

// UnmarshalYAML lee "7d", "36h", "90m"...
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseDuration(n.Value)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// ParseDuration es time.ParseDuration con el sufijo "d" (24 h).
func ParseDuration(s string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days < 0 {
			return 0, fmt.Errorf("duración %q inválida", s)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("duración %q inválida", s)
	}
	return v, nil
}

// Destination es un destino de sincronización: un remote de rclone, sin
// credenciales.
type Destination struct {
	Remote       string `yaml:"remote"`
	PublicURL    string `yaml:"public_url"`
	CacheControl bool   `yaml:"cache_control"`
}

// CacheControl son los encabezados que se suben con cada archivo.
type CacheControl struct {
	Immutable string `yaml:"immutable"`
	Mutable   string `yaml:"mutable"`
}

var (
	fingerprintRe = regexp.MustCompile(`^[0-9A-F]{40}$`)
	destNameRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	// El Origin da nombre a la suite propia (<suite>-<origin>): caracteres
	// válidos en un nombre de suite de apt.
	originRe     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+-]*$`)
	credentialRe = regexp.MustCompile(`(?i)@|password|key=|secret`)
)

// OwnSuite es el campo Suite del Release de una suite: <suite>-<origin en
// minúsculas>, por ejemplo trixie-opentepache. El Codename sigue siendo el
// nombre de la suite, así que la línea de sources.list no cambia; con
// NotAutomatic y ButAutomaticUpgrades (como backports) apt prefiere los
// paquetes de la distribución y este nombre permite pedir los del repositorio:
// apt install -t trixie-opentepache <paquete>.
func (r *RepoConfig) OwnSuite(suite string) string {
	return suite + "-" + r.OwnSuffix()
}

// OwnSuffix es el sufijo de la suite propia: el Origin en minúsculas.
func (r *RepoConfig) OwnSuffix() string { return strings.ToLower(r.Origin) }

func (r *RepoConfig) validate() error {
	if r.Keep < 1 {
		return errors.New("repo.keep: mínimo 1")
	}
	if r.Origin == "" || r.Label == "" || r.Component == "" {
		return errors.New("repo: origin, label y component no pueden estar vacíos")
	}
	if !originRe.MatchString(r.Origin) {
		return fmt.Errorf("repo.origin %q: solo letras, números, '.', '+' y '-' (da nombre a la suite <suite>-%s)", r.Origin, strings.ToLower(r.Origin))
	}
	for i, f := range r.Signing.Masters {
		if !fingerprintRe.MatchString(f) {
			return fmt.Errorf("repo.signing.masters[%d]: fingerprint inválido", i)
		}
	}
	if r.Signing.Subkey != "" && !fingerprintRe.MatchString(r.Signing.Subkey) {
		return errors.New("repo.signing.subkey: fingerprint inválido")
	}
	if r.Signing.WarnDays < 0 {
		return errors.New("repo.signing.warn_days: no puede ser negativo")
	}
	for name, d := range r.Destinations {
		if !destNameRe.MatchString(name) {
			return fmt.Errorf("repo.destinations: nombre %q inválido", name)
		}
		if d.Remote == "" {
			return fmt.Errorf("repo.destinations.%s.remote: no puede estar vacío", name)
		}
		if credentialRe.MatchString(d.Remote) {
			return fmt.Errorf("repo.destinations.%s.remote: no puede contener credenciales", name)
		}
	}
	if r.CacheControl.Immutable == "" || r.CacheControl.Mutable == "" {
		return errors.New("repo.cache_control: immutable y mutable no pueden estar vacíos")
	}
	if r.Validity.Days == 0 && r.Validity.WarnDays == 0 {
		r.Validity = Validity{Days: 30, WarnDays: 7}
	}
	if r.Validity.Days < 8 || r.Validity.Days > 90 {
		return errors.New("repo.validity.days debe estar entre 8 y 90")
	}
	if r.Validity.WarnDays < 0 || r.Validity.WarnDays >= r.Validity.Days-7 {
		return errors.New("repo.validity.warn_days deja menos de una semana entre refirmados")
	}
	return nil
}

var repositoryRe = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)

// validate comprueba la sección ci. repository puede estar vacío hasta que
// exista el repositorio en GitHub; las órdenes ci lo exigen (RequireRepository).
func (c *CI) validate(r *RepoConfig) error {
	if c.Repository != "" && !repositoryRe.MatchString(c.Repository) {
		return errors.New("ci.repository inválido")
	}
	if c.ToolRepository != "" && !repositoryRe.MatchString(c.ToolRepository) {
		return errors.New("ci.tool_repository inválido")
	}
	if c.Destination == "" {
		c.Destination = "r2"
	}
	if d, ok := r.Destinations[c.Destination]; !ok || d.PublicURL == "" {
		return fmt.Errorf("ci.destination %q no existe", c.Destination)
	}
	if c.StateBranch == "" {
		c.StateBranch = "debfactory/state"
	}
	if c.StateBranch == "main" {
		return errors.New("ci.state_branch no puede ser main")
	}
	if c.StatePRMaxAge == 0 {
		c.StatePRMaxAge = Duration(7 * 24 * time.Hour)
	}
	if c.FailureLabel == "" {
		c.FailureLabel = "pipeline-failure"
	}
	if c.Labels.CI == "" {
		c.Labels.CI = "debfactory-pr"
	}
	if c.Labels.Pub == "" {
		c.Labels.Pub = "debfactory-main"
	}
	if c.Labels.RebuildAll == "" {
		c.Labels.RebuildAll = "rebuild-all"
	}
	if c.Labels.Security == "" {
		c.Labels.Security = "security"
	}
	if c.Labels.CI == c.Labels.Pub {
		return errors.New("las etiquetas de los dos niveles deben ser distintas")
	}
	return nil
}

// RequireRepository falla si ci.repository está vacío.
func (c *CI) RequireRepository() error {
	if c.Repository == "" {
		return report.New(report.Config, "ci.repository está vacío en "+MainFile)
	}
	return nil
}

type licensesFile struct {
	Schema        int      `yaml:"schema"`
	Allowed       []string `yaml:"allowed"`
	ExceptionOnly []string `yaml:"exception_only"`
}

// Load lee y valida los dos archivos de config/ bajo root.
func Load(root string) (*Config, error) {
	var c Config
	if err := decodeStrict(filepath.Join(root, MainFile), &c); err != nil {
		return nil, configErr(MainFile, err.Error())
	}
	if err := c.validate(); err != nil {
		return nil, configErr(MainFile, err.Error())
	}
	var l licensesFile
	if err := decodeStrict(filepath.Join(root, LicensesFile), &l); err != nil {
		return nil, configErr(LicensesFile, err.Error())
	}
	if l.Schema != 1 {
		return nil, configErr(LicensesFile, "schema: debe ser 1")
	}
	if len(l.Allowed) == 0 {
		return nil, configErr(LicensesFile, "allowed: la lista está vacía")
	}
	for _, id := range l.ExceptionOnly {
		if slices.Contains(l.Allowed, id) {
			return nil, configErr(LicensesFile, fmt.Sprintf("exception_only: %s ya está en allowed", id))
		}
	}
	c.Licenses, c.ExceptionOnly = l.Allowed, l.ExceptionOnly
	return &c, nil
}

// Suite devuelve la suite con ese nombre.
func (c *Config) Suite(name string) (Suite, bool) {
	for _, s := range c.Suites {
		if s.Name == name {
			return s, true
		}
	}
	return Suite{}, false
}

// LicenseAllowed indica si el identificador SPDX está en la allowlist.
func (c *Config) LicenseAllowed(id string) bool {
	return slices.Contains(c.Licenses, id)
}

// LicenseExceptable indica si una excepción de un manifiesto puede permitir
// la licencia: debe estar en allowed o en exception_only (constitución IV).
func (c *Config) LicenseExceptable(id string) bool {
	return slices.Contains(c.Licenses, id) || slices.Contains(c.ExceptionOnly, id)
}

// WithLicenses devuelve una copia de la configuración cuya allowlist suma
// las licencias de las excepciones de un paquete (no cambia la global).
func (c *Config) WithLicenses(ids ...string) *Config {
	if len(ids) == 0 {
		return c
	}
	cp := *c
	cp.Licenses = append(slices.Clone(c.Licenses), ids...)
	return &cp
}

// Overridable indica si una etiqueta de lintian se puede silenciar
// (constitución VII: nunca las de seguridad, licencia o copyright).
func (l *Lintian) Overridable(tag string) bool {
	for _, re := range l.neverOverride {
		if re.MatchString(tag) {
			return false
		}
	}
	return true
}

var glibcPlaceholder = regexp.MustCompile(`\{[^}]*\}`)

func (c *Config) validate() error {
	if c.Schema != 1 {
		return errors.New("schema: debe ser 1")
	}
	if c.Maintainer == "" {
		return errors.New("maintainer: no puede estar vacío")
	}
	if !slices.Equal(c.Arches, []string{"amd64", "arm64"}) {
		return fmt.Errorf("arches: debe ser [amd64, arm64] (hay %v)", c.Arches)
	}
	if len(c.Suites) == 0 {
		return errors.New("suites: la lista está vacía")
	}
	if err := c.Level2.validate(); err != nil {
		return err
	}
	suffixes := map[string]string{}
	catchall := map[string]string{}
	for _, s := range c.Suites {
		if !suiteNameRe.MatchString(s.Name) {
			return fmt.Errorf("suites: nombre %q inválido", s.Name)
		}
		if s.Image == "" {
			return fmt.Errorf("suites.%s.image: no puede estar vacío", s.Name)
		}
		if s.Level2Suffix == "" {
			return fmt.Errorf("suites.%s.level2_suffix: no puede estar vacío", s.Name)
		}
		if other, dup := suffixes[s.Level2Suffix]; dup {
			return fmt.Errorf("suites.%s.level2_suffix: %q repetido (también en %s)", s.Name, s.Level2Suffix, other)
		}
		suffixes[s.Level2Suffix] = s.Name
		switch {
		case s.Distro == "":
			return fmt.Errorf("suites.%s.distro: obligatorio", s.Name)
		case !slices.Contains(Distros, s.Distro):
			return fmt.Errorf("suites.%s.distro: %q no es debian ni ubuntu", s.Name, s.Distro)
		case strings.TrimSpace(s.Label) == "":
			return fmt.Errorf("suites.%s.label: obligatorio", s.Name)
		case strings.ContainsAny(s.Label, "\r\n"):
			return fmt.Errorf("suites.%s.label: debe ser una sola línea", s.Name)
		case s.Version == "":
			return fmt.Errorf("suites.%s.version: obligatorio", s.Name)
		case strings.ContainsAny(s.Version, " \t\r\n"):
			return fmt.Errorf("suites.%s.version: sin espacios", s.Name)
		}
		if s.Catchall {
			if other, dup := catchall[s.Distro]; dup {
				return fmt.Errorf("suites: más de una suite catchall en %s (%s, %s)", s.Distro, other, s.Name)
			}
			catchall[s.Distro] = s.Name
		}
	}
	if c.Lintian.Image == "" {
		return errors.New("lintian.image: no puede estar vacío")
	}
	if !slices.Contains([]string{"error", "warning", "info", "pedantic"}, c.Lintian.FailOn) {
		return fmt.Errorf("lintian.fail_on: %q no es error, warning, info ni pedantic", c.Lintian.FailOn)
	}
	for i, tag := range c.Lintian.FalsePositiveTags {
		switch {
		case !regexp.MustCompile(`^[a-z0-9-]+$`).MatchString(tag):
			return fmt.Errorf("lintian.false_positive_tags[%d]: %q no es una etiqueta de lintian", i, tag)
		case licenseTag.MatchString(tag):
			return fmt.Errorf("lintian.false_positive_tags[%d]: %q es de licencia o copyright: nunca admite la excepción (constitución VII)", i, tag)
		}
	}
	c.Lintian.embedded = map[string]*regexp.Regexp{}
	for lib, p := range c.Lintian.EmbeddedLibraries {
		if !regexp.MustCompile(`^[a-z0-9][a-z0-9+._-]*$`).MatchString(lib) {
			return fmt.Errorf("lintian.embedded_libraries: %q no es un nombre de biblioteca de lintian", lib)
		}
		re, err := regexp.Compile(p)
		if err != nil {
			return fmt.Errorf("lintian.embedded_libraries.%s: regex inválida: %v", lib, err)
		}
		if re.NumSubexp() != 1 {
			return fmt.Errorf("lintian.embedded_libraries.%s: el patrón necesita exactamente un grupo de captura (la versión)", lib)
		}
		c.Lintian.embedded[lib] = re
	}
	c.Lintian.neverOverride = nil
	for i, p := range c.Lintian.NeverOverridePatterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return fmt.Errorf("lintian.never_override_patterns[%d]: regex inválida: %v", i, err)
		}
		c.Lintian.neverOverride = append(c.Lintian.neverOverride, re)
	}
	if len(c.ELFDependencies) == 0 {
		return errors.New("elf_dependencies: la lista está vacía")
	}
	for lib, dep := range c.ELFDependencies {
		for _, m := range glibcPlaceholder.FindAllString(dep, -1) {
			if m != "{glibc}" {
				return fmt.Errorf("elf_dependencies.%s: marcador desconocido %s (solo {glibc})", lib, m)
			}
		}
	}
	if c.CompletionsImage == "" {
		return errors.New("completions_image: no puede estar vacío")
	}
	if err := c.Repo.validate(); err != nil {
		return err
	}
	if err := c.CI.validate(&c.Repo); err != nil {
		return err
	}
	if err := c.Watch.validate(c.CI.StateBranch); err != nil {
		return err
	}
	return c.Site.validate(&c.Repo, c.Suites)
}

// UnmarshalYAML lee el mapa de suites conservando su orden y rechazando
// claves desconocidas.
func (s *Suites) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("suites: debe ser un mapa nombre -> {image, level2_suffix, distro, label, version, catchall}")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		name, body := n.Content[i].Value, n.Content[i+1]
		if body.Kind != yaml.MappingNode {
			return fmt.Errorf("suites.%s: debe ser un mapa", name)
		}
		su := Suite{Name: name}
		for j := 0; j+1 < len(body.Content); j += 2 {
			key, val := body.Content[j].Value, body.Content[j+1].Value
			switch key {
			case "image":
				su.Image = val
			case "level2_suffix":
				su.Level2Suffix = val
			case "distro":
				su.Distro = val
			case "label":
				su.Label = val
			case "version":
				su.Version = val
			case "catchall":
				switch val {
				case "true":
					su.Catchall = true
				case "false":
				default:
					return fmt.Errorf("suites.%s.catchall: %q no es true ni false", name, val)
				}
			default:
				return fmt.Errorf("suites.%s: propiedad desconocida %q", name, key)
			}
		}
		*s = append(*s, su)
	}
	return nil
}

func decodeStrict(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("el archivo está vacío")
		}
		return err
	}
	return nil
}

func configErr(file, msg string) error {
	return report.New(report.Validate, file+": "+msg)
}
