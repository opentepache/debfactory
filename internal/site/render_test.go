package site

import (
	"encoding/json"
	"encoding/xml"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestCompactSuites: un tramo seguido de 3 o más versiones es un rango; si
// no, una lista; las distribuciones sin la versión no aparecen.
func TestCompactSuites(t *testing.T) {
	m := newFixture(t).load(t)
	for _, tc := range []struct {
		suites []string
		want   string
	}{
		{[]string{"bookworm", "trixie", "forky", "sid", "noble", "resolute"}, "Debian 12–sid and Ubuntu 24.04, 26.04"},
		{[]string{"trixie", "forky", "sid"}, "Debian 13–sid"},
		{[]string{"bookworm", "forky", "sid"}, "Debian 12, 14, sid"},
		{[]string{"trixie", "forky", "resolute"}, "Debian 13, 14 and Ubuntu 26.04"},
		{[]string{"forky", "sid"}, "Debian 14, sid"}, // la etiqueta es "Debian 14 (testing)"
	} {
		if got := compactSuites(m, tc.suites, " and "); got != tc.want {
			t.Errorf("%v: %q, se esperaba %q", tc.suites, got, tc.want)
		}
	}
	if got := sentence("recursive search tool"); got != "Recursive search tool." {
		t.Errorf("sentence = %q", got)
	}
}

// TestSpanishSummaryDesc: con resumen en español (i18n.es.summary), la
// descripción española lo lleva como frase al final.
func TestSpanishSummaryDesc(t *testing.T) {
	m := newFixture(t).load(t)
	es := "gestor de versiones de Neovim"
	for i := range m.Packages {
		if m.Packages[i].Name == "bob" {
			m.Packages[i].Summary.ES = &es
		}
	}
	out := build(t, m)
	want := `<meta name="description" content="bob 4.3.0 para Debian 13–sid y Ubuntu 24.04, 26.04: .deb firmado y gratuito (amd64, arm64), se actualiza con apt upgrade. Gestor de versiones de Neovim.">`
	if !strings.Contains(read(t, out, "es/packages/bob/index.html"), want) {
		t.Errorf("falta %s", want)
	}
}

func TestHomePage(t *testing.T) {
	m := newFixture(t).load(t)
	out := build(t, m)
	home := read(t, out, "index.html")
	for _, want := range []string{
		`<html lang="en">`,
		"<title>OpenTepache: recent free software for Debian and Ubuntu</title>",
		"7267 1CD2 2168 4BF7 FDCD  FB39 65B2 7897 5D4F E04B",
		`data-debfactory-step="add"`, `data-debfactory-step="add-bookworm"`, `data-debfactory-step="add-sid"`, `data-debfactory-step="add-noble"`,
		// Una orden por versión en cada pestaña, con la suite escrita tal cual.
		`<p>Debian 13 <span class="when">(trixie)</span></p><button class="copy" type="button" hidden data-copy="cmd-add-trixie"`,
		`<p>Ubuntu 24.04 <span class="when">(noble)</span></p>`,
		"Suites: trixie\n", "Copy the block for your version. On Linux Mint, Pop!_OS and other derivatives",
		`data-debfactory-step="verify-key"`, `data-debfactory-step="remove"`,
		`<input type="radio" name="distro" id="d-detect" checked>`,
		`<a class="lang" href="/es/" hreflang="es" lang="es">Español</a>`,
		`<link rel="alternate" hreflang="x-default" href="https://apt.opentepache.org/">`,
		`<link rel="canonical" href="https://apt.opentepache.org/">`,
		// Tabla: sin descripción, disponibilidad en texto y excepciones aparte (FR-004).
		`<tr><th scope="row"><a href="/packages/bob/">bob</a></th><td class="ver">4.3.0</td><td class="when"><time datetime="2026-11-13">2026-11-13</time></td><td>Debian 13, 14, sid · Ubuntu 24.04, 26.04<span class="except">not on Debian 12</span></td><td class="arch">amd64, arm64</td></tr>`,
		`<td>Debian 12, 13, 14, sid · Ubuntu 24.04, 26.04</td>`,
		`<button class="copy" type="button" hidden data-copy="cmd-add"`,
		`<button class="theme" type="button" hidden`,
		// Gratis, para siempre: en la línea de estado y en su propia sección.
		"signed with GPG · free</p>",
		`<h2 id="h-free">Free, for good</h2>`,
		"It aims to stay free forever.",
		"Supporting the project will never be a requirement to use it.",
	} {
		if !strings.Contains(home, want) {
			t.Errorf("falta %q en la portada", want)
		}
	}
	if strings.Contains(home, "version manager for Neovim") {
		t.Error("la tabla de la portada no debe llevar descripciones (FR-004)")
	}
	// Seguridad y prioridad como backports, con la suite propia del Origin.
	plain := html.UnescapeString(home)
	for _, want := range []string{
		`<h2 id="h-safe">Why you can trust these packages</h2>`, `<h3 id="h-frank">No FrankenDebian</h3>`,
		"apt install -t trixie-opentepache on Debian 13; each package page has the command for every version.",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("falta %q en la portada", want)
		}
	}
}

func TestHomeEmpty(t *testing.T) {
	f := newFixture(t)
	for k := range f.st.Packages {
		delete(f.st.Packages, k)
	}
	f.sync(t)
	out := build(t, f.load(t))
	home := read(t, out, "index.html")
	if !strings.Contains(home, "No packages are published yet.") || !strings.Contains(home, `data-debfactory-step="add"`) {
		t.Error("portada vacía incompleta")
	}
	if _, err := os.Stat(filepath.Join(out, "packages")); !os.IsNotExist(err) {
		t.Error("no debería haber páginas de paquete")
	}
}

// TestEscape: los textos de los manifiestos salen como texto (FR-010).
func TestEscape(t *testing.T) {
	m := newFixture(t).load(t)
	m.Packages[0].Summary.EN = `<script>alert(1)</script>`
	m.Packages[0].Description.EN = []string{`<img src=x onerror=alert(1)>`}
	m.Packages[0].Homepage = `javascript:alert(1)`
	out := build(t, m)
	page := read(t, out, "packages/aqua/index.html")
	if strings.Contains(page, "<script>alert") || strings.Contains(page, "<img src=x") || strings.Contains(page, `href="javascript:`) {
		t.Error("contenido sin escapar")
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("el resumen no se escapó como texto")
	}
	// En el JSON-LD, < y > van como \u003c y \u003e: no pueden cerrar el script.
	ld := regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindStringSubmatch(page)
	if ld == nil || strings.Contains(ld[1], "<") {
		t.Errorf("JSON-LD inseguro: %v", ld)
	}
}

func TestPackagePage(t *testing.T) {
	m := newFixture(t).load(t)
	out := build(t, m)
	for _, p := range m.Packages {
		if _, err := os.Stat(filepath.Join(out, "packages", p.Name, "index.html")); err != nil {
			t.Errorf("falta la página de %s", p.Name)
		}
	}
	bob := read(t, out, "packages/bob/index.html")
	for _, want := range []string{
		"<title>Install bob 4.3.0 on Debian and Ubuntu (.deb) | OpenTepache</title>",
		`<meta name="description" content="bob 4.3.0 for Debian 13–sid and Ubuntu 24.04, 26.04: free signed .deb (amd64, arm64), updated with apt upgrade. Version manager for Neovim.">`,
		"<h1>Install bob on Debian and Ubuntu</h1>",
		`<span>version manager for Neovim</span>`,
		`<dd class="ver">4.3.0</dd>`, "<code>4.3.0-0~tepache1</code>", `<time datetime="2026-11-13">2026-11-13</time>`,
		"<dd>MIT</dd>", `<a href="https://github.com/MordechaiHadad/bob" rel="noopener">MordechaiHadad/bob</a>`,
		`<code id="cmd-install">sudo apt install bob</code>`,
		`<tr><th scope="row">Debian 12 <span class="when">(bookworm)</span></th><td class="no">no</td><td class="no">no</td></tr>`,
		`<tr><th scope="row">Debian 13 <span class="when">(trixie)</span></th><td class="yes">yes</td><td class="yes">yes</td></tr>`,
		`not on Debian 12: <span lang="en">Upstream builds on Ubuntu 24.04 and requires glibc &gt;= 2.39`,
		"Built from the official 4.3.0 release of MordechaiHadad/bob, checked with lintian and tested by installing it on Debian 13, 14, sid · Ubuntu 24.04, 26.04",
		"PREVIOUS VERSIONS", "<code>sudo apt install --allow-downgrades bob=4.2.1-0~tepache1</code>",
		`<a href="/#add">`, `<li aria-current="page">bob</li>`, "BOB(1)",
	} {
		if !strings.Contains(bob, want) {
			t.Errorf("falta %q en la página de bob", want)
		}
	}
	// Instalar el del repositorio aunque la distribución tenga uno con el
	// mismo nombre: -t con la suite propia, una orden literal por versión de
	// la distribución, solo donde la versión actual está publicada.
	for _, want := range []string{
		`<p>Debian 13 <span class="when">(trixie)</span></p>`,
		`<code id="cmd-own-trixie">sudo apt install -t trixie-opentepache bob</code>`,
		`<code id="cmd-own-noble">sudo apt install -t noble-opentepache bob</code>`,
		"To install the OpenTepache one, copy the command for your version:",
		"Which is your version? The one set when you added the repository. To see it: <code>grep Suites: /etc/apt/sources.list.d/debfactory.sources</code>",
		"It may not be the one your system reports: on Debian sid, if you used Detect, it is the testing one",
	} {
		if !strings.Contains(html.UnescapeString(bob), want) {
			t.Errorf("falta %q en la página de bob", want)
		}
	}
	if strings.Contains(bob, "cmd-own-bookworm") || strings.Contains(bob, "sed -n") {
		t.Error("la página de bob da una orden -t para bookworm (sin bob) o la orden con sed")
	}
	if strings.Contains(read(t, out, "packages/aqua/index.html"), "PREVIOUS VERSIONS") {
		t.Error("aqua no tiene versiones anteriores")
	}
}

func TestPackageWithoutManifest(t *testing.T) {
	m := newFixture(t).load(t)
	p := &m.Packages[0]
	p.Summary.EN, p.Description.EN, p.License, p.Homepage, p.Upstream = "", []string{}, "", "", ""
	out := build(t, m)
	page := read(t, out, "packages/aqua/index.html")
	if strings.Contains(page, `class="desc"`) || strings.Contains(page, "Built from") || !strings.Contains(page, `<dd class="ver">2.66.1</dd>`) {
		t.Error("página sin manifiesto incorrecta")
	}
}

// TestSEO: títulos, JSON-LD, sitemap y robots (FR-025, FR-026).
func TestSEO(t *testing.T) {
	m := newFixture(t).load(t)
	out := build(t, m)
	// JSON-LD válido en cada página.
	files, _ := Files(out)
	for _, n := range files {
		if !strings.HasSuffix(n, ".html") {
			continue
		}
		page := read(t, out, n)
		ld := regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`).FindStringSubmatch(page)
		var v map[string]any
		if ld == nil || json.Unmarshal([]byte(ld[1]), &v) != nil {
			t.Errorf("%s: JSON-LD ausente o inválido", n)
		}
		if !strings.Contains(page, `<meta property="og:image" content="https://apt.opentepache.org/assets/og.`) {
			t.Errorf("%s: falta og:image", n)
		}
	}
	bob := read(t, out, "es/packages/bob/index.html")
	for _, want := range []string{
		"<title>Instalar bob 4.3.0 en Debian y Ubuntu (.deb) | OpenTepache</title>",
		`"@type":"SoftwareApplication"`, `"softwareVersion":"4.3.0"`, `"license":"https://spdx.org/licenses/MIT"`,
		`"operatingSystem":"Debian 13, Debian 14 (testing), Debian sid, Ubuntu 24.04, Ubuntu 26.04"`, `"@type":"BreadcrumbList"`,
		`<link rel="canonical" href="https://apt.opentepache.org/es/packages/bob/">`,
	} {
		if !strings.Contains(bob, want) {
			t.Errorf("falta %q en es/packages/bob", want)
		}
	}
	// sitemap.xml: XML válido, todas las páginas en los dos idiomas.
	var sm struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(read(t, out, "sitemap.xml")), &sm); err != nil {
		t.Fatal(err)
	}
	if len(sm.URLs) != 2*(1+len(m.Packages)) {
		t.Errorf("sitemap con %d URL", len(sm.URLs))
	}
	locs := map[string]string{}
	for _, u := range sm.URLs {
		locs[u.Loc] = u.LastMod
	}
	if locs["https://apt.opentepache.org/es/packages/bob/"] != "2026-11-13" || locs["https://apt.opentepache.org/"] != m.Updated {
		t.Errorf("sitemap: %v", locs)
	}
	robots := read(t, out, "robots.txt")
	if !strings.Contains(robots, "Sitemap: https://apt.opentepache.org/sitemap.xml") || !strings.Contains(robots, "Disallow: /pool/") {
		t.Errorf("robots.txt:\n%s", robots)
	}

	// Gratis y el catálogo en los datos estructurados; idioma para Open
	// Graph; favicon declarado y en la raíz; las páginas normales se indexan.
	home := read(t, out, "es/index.html")
	for _, want := range []string{
		`"isAccessibleForFree":true`, `"@type":"ItemList"`, `"numberOfItems":4`,
		`{"@type":"ListItem","name":"bob","position":2,"url":"https://apt.opentepache.org/es/packages/bob/"}`,
		`<meta property="og:locale" content="es_MX">`, `<meta property="og:locale:alternate" content="en_US">`,
		`<link rel="icon" href="/favicon.ico" sizes="32x32">`, `<link rel="icon" href="/assets/favicon.`,
		`<link rel="apple-touch-icon" href="/apple-touch-icon.png">`, `<meta name="theme-color" content="#12161c">`,
	} {
		if !strings.Contains(home, want) {
			t.Errorf("falta %q en es/index.html", want)
		}
	}
	if !strings.Contains(bob, `"isAccessibleForFree":true`) || strings.Contains(home+bob, `name="robots"`) {
		t.Error("bob: falta isAccessibleForFree o una página normal lleva meta robots")
	}
	if read(t, out, "favicon.ico") != string(faviconICO) || read(t, out, "apple-touch-icon.png") != string(appleTouchPNG) {
		t.Error("favicon.ico o apple-touch-icon.png no están en la raíz")
	}

	// Meta descripciones: lo que distingue al repositorio y, en cada paquete,
	// versión y dónde está primero; caben en lo que muestra un buscador. Sin
	// resumen en español, la española no mezcla el inglés.
	desc := regexp.MustCompile(`<meta name="description" content="([^"]*)">`)
	for _, n := range []string{"index.html", "es/index.html", "packages/bob/index.html", "es/packages/bob/index.html"} {
		d := desc.FindStringSubmatch(read(t, out, n))
		if d == nil {
			t.Fatalf("%s sin meta descripción", n)
		}
		if l := utf8.RuneCountInString(html.UnescapeString(d[1])); l > 170 {
			t.Errorf("%s: descripción de %d caracteres: %s", n, l, d[1])
		}
	}
	if d := desc.FindStringSubmatch(home)[1]; !strings.HasPrefix(d, "Repositorio APT gratuito con versiones recientes") {
		t.Errorf("descripción de la portada: %s", d)
	}
	if d := desc.FindStringSubmatch(bob)[1]; d != "bob 4.3.0 para Debian 13–sid y Ubuntu 24.04, 26.04: .deb firmado y gratuito (amd64, arm64), se actualiza con apt upgrade." {
		t.Errorf("descripción de es/packages/bob: %s", d)
	}

	// llms.txt: para agentes de IA, todo lo necesario en Markdown.
	llms := read(t, out, "llms.txt")
	for _, want := range []string{
		"# OpenTepache\n\n> Free, signed APT repository",
		"Signing key (master key) fingerprint: `7267 1CD2 2168 4BF7 FDCD  FB39 65B2 7897 5D4F E04B`",
		"| Debian 13 | `trixie` |", "| Ubuntu 24.04 | `noble` |",
		"\nSuites: <suite>\n", "sudo curl -fsSLo /etc/apt/keyrings/debfactory.gpg https://apt.opentepache.org/debfactory.gpg",
		"sudo apt install -t <suite>-opentepache <package>",
		"- [bob](https://apt.opentepache.org/packages/bob/): version manager for Neovim. Version 4.3.0 (2026-11-13). " +
			"Available on Debian 13, 14, sid · Ubuntu 24.04, 26.04; not on Debian 12. License: MIT.",
		"It aims to stay free forever.",
		"sudo rm -f /etc/apt/sources.list.d/debfactory.sources",
	} {
		if !strings.Contains(llms, want) {
			t.Errorf("falta %q en llms.txt:\n%s", want, llms)
		}
	}
	if strings.Contains(llms, "Suites: bookworm") || strings.Contains(llms, "](https://apt.opentepache.org/packages/<") {
		t.Errorf("llms.txt con una suite concreta o un enlace con marcador:\n%s", llms)
	}
}

func TestBuildRejects(t *testing.T) {
	m := newFixture(t).load(t)
	m.Packages[0].Name = "es"
	if err := Build(m, filepath.Join(t.TempDir(), "s")); err == nil || !strings.Contains(err.Error(), `"es" no válido`) {
		t.Errorf("nombre reservado: %v", err)
	}
	for _, p := range []string{"dists/x", "pool/main/a.deb", "debfactory.gpg", "../x", "/abs"} {
		if checkPath(p) == nil {
			t.Errorf("checkPath(%q) debería fallar", p)
		}
	}
	if checkPath("es/packages/bob/index.html") != nil || checkPath("assets/site.0123.css") != nil || checkPath("sitemap.xml") != nil {
		t.Error("rutas válidas rechazadas")
	}
	m = newFixture(t).load(t)
	m.Packages[0].Description.EN = []string{strings.Repeat("x", MaxPageBytes)}
	if err := Build(m, filepath.Join(t.TempDir(), "s")); err == nil || !strings.Contains(err.Error(), "FR-022") {
		t.Errorf("presupuesto: %v", err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x"), nil, 0o644)
	if err := Build(newFixture(t).load(t), dir); err == nil || !strings.Contains(err.Error(), "no está vacío") {
		t.Errorf("directorio con contenido: %v", err)
	}
}

func TestLanguages(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(f.root, "packages", "fnm", "fnm.yaml")
	data, _ := os.ReadFile(path)
	os.WriteFile(path, append(data, "i18n:\n  es:\n    summary: gestor de versiones de Node.js\n"...), 0o644)
	m := f.load(t)
	out := build(t, m)
	files, err := Files(out)
	if err != nil {
		t.Fatal(err)
	}
	var en, es []string
	for _, n := range files {
		if !strings.HasSuffix(n, ".html") {
			continue
		}
		if strings.HasPrefix(n, "es/") {
			es = append(es, strings.TrimPrefix(n, "es/"))
		} else {
			en = append(en, n)
		}
	}
	if strings.Join(en, ",") != strings.Join(es, ",") || len(en) != 1+len(m.Packages) {
		t.Fatalf("páginas en = %v, es = %v", en, es)
	}
	data2 := regexp.MustCompile(`<code[^>]*>[^<]*</code>|<time[^>]*>[^<]*</time>|<td class="ver">[^<]*</td>`)
	for _, n := range en {
		pe, ps := read(t, out, n), read(t, out, "es/"+n)
		if !strings.Contains(pe, `<html lang="en">`) || !strings.Contains(ps, `<html lang="es">`) {
			t.Errorf("%s: lang", n)
		}
		if a, b := data2.FindAllString(pe, -1), data2.FindAllString(ps, -1); strings.Join(a, "\n") != strings.Join(b, "\n") {
			t.Errorf("%s: datos distintos entre idiomas:\n%v\n%v", n, a, b)
		}
		rel := strings.TrimSuffix(n, "index.html")
		if !strings.Contains(pe, `href="/es/`+rel+`" hreflang="es"`) || !strings.Contains(ps, `href="/`+rel+`" hreflang="en"`) {
			t.Errorf("%s: falta el enlace al otro idioma", n)
		}
	}
	if !strings.Contains(read(t, out, "es/packages/fnm/index.html"), "<span>gestor de versiones de Node.js</span>") {
		t.Error("falta el resumen traducido de fnm")
	}
	esBob := read(t, out, "es/packages/bob/index.html")
	if !strings.Contains(esBob, `<span lang="en">version manager for Neovim</span>`) {
		t.Error("el resumen sin traducir de bob debe ir con lang=en")
	}
	if !strings.Contains(esBob, `<div lang="en" class="desc">`) {
		t.Error("la descripción sin traducir debe ir con lang=en")
	}
}

func TestDeterministic(t *testing.T) {
	m := newFixture(t).load(t)
	a, b := build(t, m), build(t, m)
	da, err := Digest(a)
	if err != nil {
		t.Fatal(err)
	}
	db, _ := Digest(b)
	if da != db {
		t.Error("dos Build del mismo modelo difieren")
	}
	m2 := newFixture(t).load(t)
	if dc, _ := Digest(build(t, m2)); dc != da {
		t.Error("dos Load del mismo estado difieren")
	}
	m.Serial++
	if dd, _ := Digest(build(t, m)); dd == da {
		t.Error("el digest no cambia con el contenido")
	}
}

func TestI18nKeys(t *testing.T) {
	strs, err := LoadI18n()
	if err != nil {
		t.Fatal(err)
	}
	if strs["en"]["lang_name"] != "English" || strs["es"]["lang_name"] != "Español" {
		t.Error("lang_name")
	}
	if verbs("a %s b %d %%") != "sd%" {
		t.Errorf("verbs = %q", verbs("a %s b %d %%"))
	}
}

// TestRequestAndStar: la portada y el pie de cada página invitan a pedir un
// paquete (issue con la plantilla solicitar-paquete) y a dar una estrella al
// repositorio de paquetes, en los dos idiomas.
func TestRequestAndStar(t *testing.T) {
	m := newFixture(t).load(t)
	out := build(t, m)
	issue := `href="` + m.Source + `/issues/new?template=solicitar-paquete.yml"`
	for page, want := range map[string][]string{
		"index.html":                 {issue, "Request it by opening a GitHub issue", `href="` + m.Source + `">star it on GitHub`},
		"es/index.html":              {issue, "Pídelo abriendo un issue en GitHub", "dale una estrella en GitHub"},
		"packages/bob/index.html":    {issue, "star it on GitHub"},
		"es/packages/bob/index.html": {issue, "dale una estrella en GitHub"},
	} {
		got := read(t, out, page)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: falta %q", page, w)
			}
		}
	}
}

// TestEmbeddedShown (constitución 1.16.0): la página del paquete y llms.txt
// dicen que el binario trae una copia embebida y su versión, solo si el
// manifiesto que la declara es el de la versión publicada.
func TestEmbeddedShown(t *testing.T) {
	m := newFixture(t).load(t)
	for i := range m.Packages {
		if m.Packages[i].Name == "bob" {
			m.Packages[i].Embedded = []Embedded{{Library: "zlib", Version: "1.3.1", Upstream: "4.3.0"}}
		}
		if m.Packages[i].Name == "fnm" {
			m.Packages[i].Embedded = []Embedded{{Library: "zlib", Version: "1.3.2", Upstream: "9.9.9"}}
		}
	}
	out := build(t, m)
	for page, want := range map[string]string{
		"packages/bob/index.html":    `<dt>Embedded copy</dt><dd>zlib 1.3.1 <span class="embedded-note">the official binary carries its own copy`,
		"es/packages/bob/index.html": `<dt>Copia embebida</dt><dd>zlib 1.3.1 <span class="embedded-note">el binario oficial trae su propia copia`,
		"llms.txt":                   "License: MIT. Embeds its own copy of zlib 1.3.1 (official binary; system security updates do not reach it).",
	} {
		if !strings.Contains(read(t, out, page), want) {
			t.Errorf("falta en %s: %s", page, want)
		}
	}
	if strings.Contains(read(t, out, "packages/fnm/index.html"), "Embedded copy") || strings.Contains(read(t, out, "llms.txt"), "zlib 1.3.2") {
		t.Error("una copia declarada para otra versión upstream no se muestra")
	}
}
