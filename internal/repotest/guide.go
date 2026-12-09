// Package repotest ejecuta las pruebas E2E del repositorio APT: sirve un
// árbol publicado con Caddy en contenedor y ejecuta los bloques de
// docs/usuario.md en contenedores limpios de cada suite
// (specs/002-signed-apt-repo, FR-032).
package repotest

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"debfactory/internal/site"
)

// GuideFile es la guía de usuario, relativa a la raíz del repositorio.
const GuideFile = "docs/usuario.md"

// PlaceholderURL es la URL de la guía mientras repo.url esté vacía.
const PlaceholderURL = "https://apt.example.org"

var fence = regexp.MustCompile("^```sh debfactory:([a-z]+)\\s*$")

// Blocks extrae los bloques ejecutables (```sh debfactory:<paso>) de la
// guía, cada uno como script entero.
func Blocks(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blocks := map[string]string{}
	var step string
	var cur []string
	for _, line := range strings.Split(string(data), "\n") {
		if step == "" {
			if m := fence.FindStringSubmatch(line); m != nil {
				step, cur = m[1], nil
			}
			continue
		}
		if strings.TrimSpace(line) == "```" {
			if _, dup := blocks[step]; dup {
				return nil, fmt.Errorf("%s: bloque %q repetido", path, step)
			}
			blocks[step] = strings.Join(cur, "\n") + "\n"
			step = ""
			continue
		}
		cur = append(cur, line)
	}
	if step != "" {
		return nil, fmt.Errorf("%s: bloque %q sin cerrar", path, step)
	}
	return blocks, nil
}

// ModelBlocks son los bloques ejecutables de la portada del sitio web
// (specs/006-repo-website, research D8), por paso: los que exporta
// debfactory en site.json y opentepache-site escribe tal cual en cada
// <code data-debfactory-step="<paso>">.
func ModelBlocks(m *site.Model) map[string]string {
	c := m.Commands
	blocks := map[string]string{}
	for _, cmd := range append([]site.Command{c.Detect, c.Verify, c.Remove}, suiteCommands(c.Suites)...) {
		blocks[cmd.Step] = cmd.Script + "\n"
	}
	return blocks
}

func suiteCommands(ss []site.SuiteCommand) []site.Command {
	var cs []site.Command
	for _, s := range ss {
		cs = append(cs, s.Command)
	}
	return cs
}

// Render prepara un bloque para ejecutarlo como root en un contenedor:
// quita "sudo " al principio de las líneas y tras "&& ", y sustituye la URL pública por
// testURL y los marcadores <suite>, <version>, etc. por vars. Si vars tiene
// "packages", sustituye la lista de paquetes de "apt-get install -y".
func Render(block, publicURL, testURL string, vars map[string]string) string {
	var out []string
	for _, l := range strings.Split(block, "\n") {
		// Los clientes de prueba son root: sin sudo, también en líneas con
		// sangría (bloques if).
		body := strings.TrimLeft(l, " \t")
		indent := l[:len(l)-len(body)]
		out = append(out, indent+strings.ReplaceAll(strings.TrimPrefix(body, "sudo "), "&& sudo ", "&& "))
	}
	s := strings.Join(out, "\n")
	if publicURL == "" {
		publicURL = PlaceholderURL
	}
	s = strings.ReplaceAll(s, strings.TrimSuffix(publicURL, "/"), strings.TrimSuffix(testURL, "/"))
	for k, v := range vars {
		if k == "packages" {
			s = installList.ReplaceAllString(s, "${1} "+v)
			continue
		}
		s = strings.ReplaceAll(s, "<"+k+">", v)
	}
	return s
}

var installList = regexp.MustCompile(`(?m)^(apt-get install -y) [a-z0-9 .+-]+$`)

// CountCommands cuenta los comandos de un bloque; un heredoc cuenta como
// parte del comando que lo abre (FR-031).
func CountCommands(block string) int {
	n := 0
	end := ""
	for _, l := range strings.Split(block, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case end != "":
			if t == end {
				end = ""
			}
		case t == "" || strings.HasPrefix(t, "#"):
		default:
			n++
			if i := strings.Index(t, "<<"); i >= 0 {
				end = strings.Trim(strings.TrimSpace(t[i+2:]), `'"-`)
			}
		}
	}
	return n
}
