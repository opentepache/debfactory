package ci

import (
	"context"
	"strings"
	"testing"
)

// TestContentPolicy (specs/012, T009): solo cuentan las claves de política
// de contenido, comparadas como YAML decodificado; un archivo ilegible o
// ausente cuenta como cambio.
func TestContentPolicy(t *testing.T) {
	ctx := context.Background()
	const main0 = `schema: 1
maintainer: A <a@a>
lintian:
  fail_on: error
  never_override_patterns: [a, b]
elf_dependencies: {libc.so.6: "libc6 (>= {glibc})"}
completions_image: "debian:trixie"
site:
  app: /srv/a
`
	const lic0 = "schema: 1\nallowed: [MIT, Apache-2.0]\nexception_only: []\n"
	cases := []struct {
		name      string
		main, lic string // vacío: igual que la base; "-": borrado
		want      string
	}{
		{name: "sin cambios de valor (comentarios y orden)", main: "# comentario\nsite: {app: /srv/a}\n" + strings.Replace(main0, "site:\n  app: /srv/a\n", "", 1),
			lic: "# x\nallowed: [MIT, Apache-2.0]\nschema: 1\nexception_only: []\n"},
		{name: "site.app", main: strings.Replace(main0, "/srv/a", "/srv/b", 1)},
		{name: "lintian", main: strings.Replace(main0, "[a, b]", "[a, b, c]", 1), want: "lintian"},
		{name: "licencias", lic: strings.Replace(lic0, "MIT, ", "", 1), want: "licenses"},
		{name: "varias, en orden", main: strings.NewReplacer("[a, b]", "[a]", "A <a@a>", "B <b@b>", "trixie", "forky", "libc6", "libc7").Replace(main0) + "level2: {tmpfs_max: 8G}\n",
			lic: strings.Replace(lic0, "[]", "[GPL-3.0-only]", 1), want: "licenses lintian elf_dependencies maintainer completions_image level2"},
		{name: "borrado", lic: "-", want: "licenses"},
		{name: "YAML inválido", main: "lintian: [\n", want: "lintian elf_dependencies maintainer completions_image level2"},
	}
	for _, c := range cases {
		r := newToolRepo(t)
		base := r.commit(map[string]string{"config/debfactory.yaml": main0, "config/licenses.yaml": lic0})
		files := map[string]string{}
		var changed []string
		if c.main != "" {
			files["config/debfactory.yaml"] = c.main
			changed = append(changed, "config/debfactory.yaml")
		}
		if c.lic != "" {
			files["config/licenses.yaml"] = strings.TrimPrefix(c.lic, "-")
			changed = append(changed, "config/licenses.yaml")
		}
		r.commit(files)
		if got := strings.Join(ContentPolicy(ctx, r.dir, base, changed), " "); got != c.want {
			t.Errorf("%s: %q, se esperaba %q", c.name, got, c.want)
		}
	}
	// La base no existe: todo lo que está en changed cuenta.
	r := newToolRepo(t)
	r.commit(map[string]string{"config/licenses.yaml": lic0})
	if got := ContentPolicy(ctx, r.dir, strings.Repeat("0", 40), []string{"config/licenses.yaml"}); strings.Join(got, " ") != "licenses" {
		t.Errorf("base inexistente: %v", got)
	}
	// Un archivo fuera de changed no se mira.
	if got := ContentPolicy(ctx, r.dir, strings.Repeat("0", 40), []string{"packages/x.yaml"}); len(got) != 0 {
		t.Errorf("sin archivos de configuración: %v", got)
	}
}
