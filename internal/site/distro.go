package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// DistroVersion es el paquete equivalente de una distribución en una suite
// (specs/021-package-pages, contracts/site-data.md). Version vacía: lo
// incluye con una numeración propia.
type DistroVersion struct {
	Package string `json:"package"`
	Version string `json:"version"`
}

// DistroData es <data>/site/distro.json: lo que traen Debian y Ubuntu, con la
// fecha de la última consulta correcta de cada una.
type DistroData struct {
	Schema   int                                 `json:"schema"`
	Checked  map[string]string                   `json:"checked"`
	Packages map[string]map[string]DistroVersion `json:"packages"`
}

// DistroPath es distro.json en <data>.
func DistroPath(dataDir string) string { return filepath.Join(dataDir, "site", "distro.json") }

// distroNames son los paquetes que en las distribuciones se llaman de otra
// forma. yq es allí otro programa (kislyuk/yq).
var distroNames = map[string]string{"yq": "yq-go"}

// Madison son los servicios públicos de versiones de cada distribución; las
// pruebas los cambian.
var Madison = map[string]string{
	"debian": "https://qa.debian.org/madison.php?table=debian&text=on",
	"ubuntu": "https://people.canonical.com/~ubuntu-archive/madison.cgi?text=on",
}

const maxMadison = 4 << 20

// ReadDistro lee distro.json; sin archivo devuelve uno vacío.
func ReadDistro(path string) (*DistroData, error) {
	d := &DistroData{Schema: 1, Checked: map[string]string{}, Packages: map[string]map[string]DistroVersion{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return nil, siteErr("%v", err)
	}
	var got DistroData
	if err := json.Unmarshal(data, &got); err != nil {
		return nil, siteErr("%s: %v", path, err)
	}
	if got.Schema != 1 {
		return nil, siteErr("%s: schema %d no soportado", path, got.Schema)
	}
	if got.Checked != nil {
		d.Checked = got.Checked
	}
	if got.Packages != nil {
		d.Packages = got.Packages
	}
	return d, nil
}

// UpdateDistro consulta las versiones de los paquetes en cada distribución y
// reemplaza en d las de las que respondieron bien. Una que falla o responde
// vacío conserva sus datos y su fecha (FR-008), y su error se devuelve.
func UpdateDistro(ctx context.Context, client *http.Client, d *DistroData, suites []Suite, packages []string, now time.Time) error {
	var errs []error
	byDistro := map[string][]string{}
	for _, s := range suites {
		byDistro[s.Distro] = append(byDistro[s.Distro], s.Name)
	}
	names := map[string]string{} // nombre en la distribución → el nuestro
	for _, p := range packages {
		n := p
		if o, ok := distroNames[p]; ok {
			n = o
		}
		names[n] = p
	}
	for _, distro := range []string{"debian", "ubuntu"} {
		mine := byDistro[distro]
		if len(mine) == 0 || len(names) == 0 {
			continue
		}
		body, err := madison(ctx, client, Madison[distro], distro, mine, names)
		if err != nil {
			errs = append(errs, siteErr("versiones de %s: %v", distro, err))
			continue
		}
		found := parseMadison(body, mine, names)
		if len(found) == 0 {
			errs = append(errs, siteErr("versiones de %s: la respuesta no trae ningún paquete", distro))
			continue
		}
		for p, bySuite := range d.Packages {
			for _, s := range mine {
				delete(bySuite, s)
			}
			if len(bySuite) == 0 {
				delete(d.Packages, p)
			}
		}
		for p, bySuite := range found {
			if d.Packages[p] == nil {
				d.Packages[p] = map[string]DistroVersion{}
			}
			for s, v := range bySuite {
				d.Packages[p][s] = v
			}
		}
		d.Checked[distro] = now.UTC().Format(time.DateOnly)
	}
	return errors.Join(errs...)
}

func madison(ctx context.Context, client *http.Client, base, distro string, suites []string, names map[string]string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	var list []string
	for n := range names {
		list = append(list, n)
	}
	slices.Sort(list)
	ask := slices.Clone(suites)
	if distro == "ubuntu" {
		for _, s := range suites {
			ask = append(ask, s+"-updates", s+"-security")
		}
	}
	q := u.Query()
	q.Set("package", strings.Join(list, " "))
	q.Set("s", strings.Join(ask, ","))
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "debfactory")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("respuesta %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMadison))
	return string(data), err
}

// parseMadison lee "paquete | versión | suite[-bolsa][/componente] | arquitecturas" y
// se queda con la mayor versión que tenga un binario para amd64 o arm64.
func parseMadison(body string, suites []string, names map[string]string) map[string]map[string]DistroVersion {
	full := map[string]map[string]string{}
	for _, line := range strings.Split(body, "\n") {
		f := strings.Split(line, "|")
		if len(f) != 4 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		ours, ok := names[f[0]]
		suite, _, _ := strings.Cut(f[2], "/")
		suite = strings.TrimSuffix(strings.TrimSuffix(suite, "-updates"), "-security")
		if !ok || !slices.Contains(suites, suite) || !hasBinary(f[3]) {
			continue
		}
		if full[ours] == nil {
			full[ours] = map[string]string{}
		}
		if cur, ok := full[ours][suite]; !ok || CompareDebian(f[1], cur) > 0 {
			full[ours][suite] = f[1]
		}
	}
	out := map[string]map[string]DistroVersion{}
	for p, bySuite := range full {
		name := p
		if o, ok := distroNames[p]; ok {
			name = o
		}
		out[p] = map[string]DistroVersion{}
		for s, v := range bySuite {
			out[p][s] = DistroVersion{Package: name, Version: upstreamVersion(v)}
		}
	}
	return out
}

func hasBinary(archs string) bool {
	for _, a := range strings.Split(archs, ",") {
		if a = strings.TrimSpace(a); a == "amd64" || a == "arm64" || a == "all" {
			return true
		}
	}
	return false
}

var upstreamRE = regexp.MustCompile(`^[0-9]+(\.[0-9]+)+[a-z]?((~|-)?(alpha|beta|rc|pre)[.0-9]*)?`)

// upstreamVersion recorta una versión de Debian a la de upstream: sin época,
// revisión ni sufijos de reempaquetado. Sin un número con punto (el zig de
// Ubuntu es "4ubuntu2") devuelve "".
func upstreamVersion(v string) string {
	if _, rest, ok := strings.Cut(v, ":"); ok {
		v = rest
	}
	if i := strings.LastIndex(v, "-"); i >= 0 {
		v = v[:i]
	}
	return upstreamRE.FindString(v)
}

// fillDistro pone en el modelo lo que trae cada distribución, solo de las
// suites configuradas.
func fillDistro(m *Model, d *DistroData) {
	if len(d.Checked) == 0 {
		return
	}
	m.DistroChecked = d.Checked
	for i := range m.Packages {
		p := &m.Packages[i]
		for _, s := range m.Repo.Suites {
			if v, ok := d.Packages[p.Name][s.Name]; ok {
				if p.Distro == nil {
					p.Distro = map[string]DistroVersion{}
				}
				p.Distro[s.Name] = v
			}
		}
	}
}
