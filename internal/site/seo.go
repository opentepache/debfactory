package site

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"strings"
)

// homeSEO devuelve el título, la meta descripción y el JSON-LD de la portada
// (FR-025).
func homeSEO(m *Model, t Strings, lang string) (title, desc string, ld template.JS) {
	names := make([]string, 0, len(m.Packages))
	for _, p := range m.Packages {
		names = append(names, p.Name)
	}
	title = fmt.Sprintf(t["seo_home_title"], m.Name)
	desc = fmt.Sprintf(t["seo_home_desc"], strings.Join(names, ", "))
	site := map[string]any{
		"@type":               "WebSite",
		"name":                m.Name,
		"url":                 m.URL + langRoot(lang),
		"inLanguage":          lang,
		"description":         desc,
		"isAccessibleForFree": true,
	}
	// El catálogo: cada paquete con su página, para que buscadores y agentes
	// lo encuentren sin recorrer la tabla.
	items := make([]map[string]any, 0, len(m.Packages))
	for i, p := range m.Packages {
		items = append(items, map[string]any{"@type": "ListItem", "position": i + 1, "name": p.Name,
			"url": m.URL + langRoot(lang) + "packages/" + p.Name + "/"})
	}
	list := map[string]any{"@type": "ItemList", "name": t["packages_title"], "numberOfItems": len(items), "itemListElement": items}
	ld = jsonLD(map[string]any{"@context": "https://schema.org", "@graph": []any{site, list}})
	return title, desc, ld
}

// packageSEO devuelve el título, la meta descripción y el JSON-LD de la
// página de un paquete: SoftwareApplication y BreadcrumbList (FR-025).
func packageSEO(m *Model, p *Package, t Strings, lang string) (title, desc string, ld template.JS) {
	cur := p.Versions[0]
	title = fmt.Sprintf(t["seo_pkg_title"], p.Name, cur.Upstream, m.Name)
	summary := p.Summary.EN
	if lang == "es" && p.Summary.ES != nil {
		summary = *p.Summary.ES
	}
	if summary == "" {
		summary = p.Name
	}
	desc = fmt.Sprintf(t["seo_pkg_desc"], p.Name, summary, cur.Available)
	var oses []string
	for _, s := range m.Repo.Suites {
		for _, in := range cur.Suites {
			if s.Name == in {
				oses = append(oses, s.Label)
			}
		}
	}
	app := map[string]any{
		"@type":               "SoftwareApplication",
		"name":                p.Name,
		"softwareVersion":     cur.Upstream,
		"applicationCategory": "DeveloperApplication",
		"operatingSystem":     strings.Join(oses, ", "),
		"datePublished":       cur.Published,
		"url":                 m.URL + langRoot(lang) + "packages/" + p.Name + "/",
		"description":         summary,
		"offers":              map[string]any{"@type": "Offer", "price": "0", "priceCurrency": "USD"},
		"isAccessibleForFree": true,
	}
	if p.License != "" {
		app["license"] = "https://spdx.org/licenses/" + p.License
	}
	if p.Homepage != "" {
		app["sameAs"] = p.Homepage
	}
	crumbs := map[string]any{
		"@type": "BreadcrumbList",
		"itemListElement": []map[string]any{
			{"@type": "ListItem", "position": 1, "name": m.Name, "item": m.URL + langRoot(lang)},
			{"@type": "ListItem", "position": 2, "name": p.Name, "item": app["url"]},
		},
	}
	ld = jsonLD(map[string]any{"@context": "https://schema.org", "@graph": []any{app, crumbs}})
	return title, desc, ld
}

// jsonLD serializa los datos estructurados. encoding/json escapa <, > y &,
// así que el resultado no puede cerrar el <script> que lo contiene.
func jsonLD(v any) template.JS {
	data, err := json.Marshal(v)
	if err != nil {
		return template.JS("{}")
	}
	return template.JS(data)
}

// sitemap lista todas las páginas en todos los idiomas, con sus alternativas
// y la fecha de publicación más reciente (FR-026).
func sitemap(m *Model) []byte {
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">` + "\n")
	entry := func(rel, lastmod string) {
		for _, lang := range Langs {
			fmt.Fprintf(&b, "  <url>\n    <loc>%s</loc>\n", xmlEscape(m.URL+langRoot(lang)+rel))
			if lastmod != "" {
				fmt.Fprintf(&b, "    <lastmod>%s</lastmod>\n", lastmod)
			}
			for _, alt := range Langs {
				fmt.Fprintf(&b, "    <xhtml:link rel=\"alternate\" hreflang=\"%s\" href=\"%s\"/>\n", alt, xmlEscape(m.URL+langRoot(alt)+rel))
			}
			fmt.Fprintf(&b, "    <xhtml:link rel=\"alternate\" hreflang=\"x-default\" href=\"%s\"/>\n", xmlEscape(m.URL+langRoot(Langs[0])+rel))
			b.WriteString("  </url>\n")
		}
	}
	entry("", m.Updated)
	for _, p := range m.Packages {
		entry("packages/"+p.Name+"/", p.Versions[0].Published)
	}
	b.WriteString("</urlset>\n")
	return b.Bytes()
}

// robots permite todo el sitio, deja fuera del índice el repositorio APT y
// anuncia el sitemap.
func robots(m *Model) []byte {
	return []byte("User-agent: *\nDisallow: /dists/\nDisallow: /pool/\nAllow: /\n\nSitemap: " + m.URL + "/sitemap.xml\n")
}

// llms es /llms.txt (https://llmstxt.org/): lo que un agente de IA necesita
// para responder sobre el repositorio sin recorrer el HTML. Markdown en
// inglés, generado desde lo publicado: qué es, la llave, las suites, cómo
// agregarlo e instalar, y cada paquete con su versión y disponibilidad. t son
// los textos en inglés.
func llms(m *Model, t Strings) []byte {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w("# %s\n\n", m.Name)
	w("> Free, signed APT repository with recent versions of free software for Debian and Ubuntu "+
		"(%s). Each package comes from its project's official stable release, passes lintian and is "+
		"install-tested on every supported release before it is signed and published.\n\n",
		strings.Join(m.Repo.Architectures, " and "))
	w("- Website: %s/ (English) and %s/es/ (Spanish), with a page per package.\n", m.URL, m.URL)
	for _, f := range m.Repo.Keyring.Fingerprints {
		w("- Signing key (master key) fingerprint: `%s`\n", f)
	}
	w("- Key: %s/%s, installed as `%s` and trusted only for this repository (`Signed-By`).\n",
		m.URL, m.Repo.Keyring.Path, m.Repo.Keyring.InstalledAs)
	w("- %s\n\n", t["free_now"])

	w("## Supported releases\n\n| Release | Suite |\n|---|---|\n")
	for _, s := range m.Repo.Suites {
		w("| %s | `%s` |\n", s.Label, s.Name)
	}
	w("\nOn Linux Mint, Pop!_OS and other derivatives, use the suite of the Ubuntu or Debian release " +
		"they are based on.\n\n")

	if len(m.Commands.Suites) > 0 {
		first := m.Commands.Suites[0]
		script := strings.Replace(first.Script, "Suites: "+first.Suite+"\n", "Suites: <suite>\n", 1)
		w("## Add the repository\n\nReplace `<suite>` with the suite from the table above:\n\n```sh\n%s\n```\n\n", script)
	}

	w("## Install\n\n```sh\nsudo apt install <package>\n```\n\n")
	w("Like backports, the repository has low priority (`NotAutomatic: yes`, `ButAutomaticUpgrades: yes`): "+
		"if the distribution also has the package, apt installs the distribution's. To install this "+
		"repository's version, use its own suite; it keeps being upgraded from here:\n\n"+
		"```sh\nsudo apt install -t <suite>-%s <package>\n```\n\n", m.Repo.OwnSuffix)

	w("## Packages\n\n")
	for _, p := range m.Packages {
		cur := p.Versions[0]
		summary := p.Summary.EN
		if summary == "" {
			summary = p.Name
		}
		w("- [%s](%s/packages/%s/): %s. Version %s (%s). Available on %s", p.Name, m.URL, p.Name,
			strings.TrimSuffix(summary, "."), cur.Upstream, cur.Published, cur.Available)
		if cur.Missing != "" {
			w("; not on %s", cur.Missing)
		}
		w(".")
		if p.License != "" {
			w(" License: %s.", p.License)
		}
		if p.Homepage != "" {
			w(" Project: %s", p.Homepage)
		}
		w("\n")
	}

	w("\n## Remove the repository\n\n```sh\n%s\n```\n\nInstalled packages are kept.\n\n", m.Commands.Remove.Script)

	w("## Optional\n\n")
	w("- Provenance: each published version has a page at `%s/packages/<package>/<version>/` and a "+
		"`provenance.json` next to it, with the commit, the build and the attestations.\n", m.URL)
	w("- [Machine-readable catalog](%s/%s): every package, version and command as JSON.\n", m.URL, ModelFile)
	if m.Source != "" {
		w("- [User guide](%s/blob/main/docs/user.md)\n", m.Source)
		w("- [Request a package](%s/issues/new?template=solicitar-paquete.yml)\n", m.Source)
		w("- [Source of the recipes](%s)\n", m.Source)
	}
	return []byte(b.String())
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
