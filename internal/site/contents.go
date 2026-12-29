package site

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Contents es lo que instala la versión actual de un paquete
// (specs/021-package-pages, contracts/site-data.md).
type Contents struct {
	Arch        string   `json:"arch"` // arquitectura de los tamaños
	Commands    []string `json:"commands"`
	Completions []string `json:"completions"` // bash, fish, zsh
	ManPages    int      `json:"man_pages"`
	Depends     []string `json:"depends"`
	Download    int64    `json:"download"`  // bytes del .deb
	Installed   int64    `json:"installed"` // KiB
}

// fillContents completa Contents de cada paquete con los índices Packages y
// Contents de la generación. Un índice Contents que falta deja el dato vacío
// y avisa: es informativo y no detiene la exportación.
func fillContents(m *Model, genDir string, warn func(string)) {
	type key struct{ suite, arch string }
	files := map[key]map[string][]string{}
	stanzas := map[key]map[string]map[string]string{}
	for i := range m.Packages {
		p := &m.Packages[i]
		if len(p.Versions) == 0 || len(p.Versions[0].Suites) == 0 || len(p.Versions[0].Architectures) == 0 {
			continue
		}
		v := p.Versions[0]
		k := key{v.Suites[0], v.Architectures[0]}
		if _, ok := files[k]; !ok {
			dir := filepath.Join(genDir, "dists", k.suite, m.Repo.Component)
			data, err := readGzip(filepath.Join(dir, "Contents-"+k.arch+".gz"))
			if err != nil && warn != nil {
				warn("site: sin el contenido de los paquetes: " + err.Error())
			}
			files[k] = contentsFiles(data)
			data, err = os.ReadFile(filepath.Join(dir, "binary-"+k.arch, "Packages"))
			if err != nil && warn != nil {
				warn("site: sin los datos de los paquetes: " + err.Error())
			}
			stanzas[k] = packagesStanzas(data)
		}
		list, st := files[k][p.Name], stanzas[k][p.Name+" "+v.SuiteVersion(k.suite)]
		if len(list) == 0 || st == nil {
			continue
		}
		p.Contents = newContents(k.arch, list, st)
	}
}

func newContents(arch string, files []string, st map[string]string) *Contents {
	c := &Contents{Arch: arch, Commands: []string{}, Completions: []string{}, Depends: dependsNames(st["Depends"])}
	c.Download, _ = strconv.ParseInt(st["Size"], 10, 64)
	c.Installed, _ = strconv.ParseInt(st["Installed-Size"], 10, 64)
	// Un archivo se repite si el índice trae varias versiones del paquete.
	files = slices.Compact(slices.Sorted(slices.Values(files)))
	for _, f := range files {
		switch dir := path.Dir(f); {
		case dir == "usr/bin" || dir == "usr/sbin" || dir == "usr/games":
			c.Commands = append(c.Commands, path.Base(f))
		case strings.HasPrefix(f, "usr/share/man/"):
			c.ManPages++
		}
		for shell, dir := range map[string]string{
			"bash": "usr/share/bash-completion/completions/",
			"fish": "usr/share/fish/vendor_completions.d/",
			"zsh":  "usr/share/zsh/vendor-completions/",
		} {
			if strings.HasPrefix(f, dir) && !slices.Contains(c.Completions, shell) {
				c.Completions = append(c.Completions, shell)
			}
		}
	}
	slices.Sort(c.Commands)
	slices.Sort(c.Completions)
	return c
}

// maxContents limita lo que se descomprime de un índice propio.
const maxContents = 256 << 20

func readGzip(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(z, maxContents))
}

// contentsFiles lee un índice Contents: "ruta  sección/paquete[,…]" por línea.
func contentsFiles(data []byte) map[string][]string {
	out := map[string][]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t")
		i := strings.LastIndexAny(line, " \t")
		if i < 0 {
			continue
		}
		file := strings.TrimPrefix(strings.TrimRight(line[:i], " \t"), "./")
		for _, q := range strings.Split(line[i+1:], ",") {
			name := path.Base(q)
			out[name] = append(out[name], file)
		}
	}
	return out
}

// packagesStanzas son los campos de una línea de cada entrada de un índice
// Packages, por "paquete versión".
func packagesStanzas(data []byte) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, block := range strings.Split(string(data), "\n\n") {
		st := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			if k, v, ok := strings.Cut(line, ": "); ok && !strings.HasPrefix(line, " ") {
				st[k] = strings.TrimSpace(v)
			}
		}
		if st["Package"] != "" {
			out[st["Package"]+" "+st["Version"]] = st
		}
	}
	return out
}

// dependsNames deja los nombres de un campo Depends, sin versiones:
// "libc6 (>= 2.36), a | b" → ["libc6", "a | b"].
func dependsNames(field string) []string {
	out := []string{}
	for _, d := range strings.Split(field, ",") {
		var alts []string
		for _, a := range strings.Split(d, "|") {
			if f := strings.Fields(a); len(f) > 0 {
				alts = append(alts, f[0])
			}
		}
		if s := strings.Join(alts, " | "); s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
