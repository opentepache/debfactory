// Command fakesite imita `opentepache-site publish --data <data>` en el E2E
// de debfactory (specs/011-site-app, T036), sin depender del repositorio del
// sitio ni de la red: lee <data>/site/site.json, comprueba su schema y su
// serial contra la generación vigente, y escribe la línea de resumen con los
// paquetes que encontró. Los códigos de salida son los de contracts/cli.md.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	if len(os.Args) != 4 || os.Args[1] != "publish" || os.Args[2] != "--data" {
		fmt.Fprintln(os.Stderr, "fakesite: uso: fakesite publish --data DIR")
		os.Exit(2)
	}
	os.Exit(run(os.Args[3]))
}

func run(data string) int {
	fail := func(code int, format string, args ...any) int {
		fmt.Fprintf(os.Stderr, "opentepache-site: "+format+"\n", args...)
		return code
	}
	pub := filepath.Join(data, "public")
	cur, err := os.Readlink(filepath.Join(pub, "current"))
	if err != nil {
		fmt.Println("site: no hay ninguna generación publicada; nada que generar (fakesite)")
		return 0
	}
	var gen struct {
		Serial int `json:"serial"`
	}
	if err := readJSON(filepath.Join(pub, filepath.Base(cur)+".json"), &gen); err != nil {
		return fail(1, "%v", err)
	}
	var m struct {
		Schema   int `json:"schema"`
		Serial   int `json:"serial"`
		Packages []struct {
			Name string `json:"name"`
		} `json:"packages"`
	}
	if err := readJSON(filepath.Join(data, "site", "site.json"), &m); err != nil {
		return fail(4, "%v", err)
	}
	if m.Schema != 1 {
		return fail(5, "site.json: schema %d no soportado", m.Schema)
	}
	if m.Serial != gen.Serial {
		return fail(4, "site.json describe el serial %d y la generación vigente es %d", m.Serial, gen.Serial)
	}
	var names []string
	for _, p := range m.Packages {
		names = append(names, p.Name)
	}
	sort.Strings(names)
	fmt.Printf("site: serial %d, paquetes %s (fakesite)\n", m.Serial, strings.Join(names, " "))
	return 0
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
