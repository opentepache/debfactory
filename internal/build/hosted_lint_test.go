package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/config"
	"debfactory/internal/lint"
	"debfactory/internal/report"
)

// TestHostedLevel2Lintian (specs/010, T038): level2 build pasa lintian al
// .deb de su variante; un error falla el job con la etiqueta y no deja
// build.json; con overrides válidos deja lintian {result: pass, overrides};
// una etiqueta prohibida en overrides sigue fallando.
func TestHostedLevel2Lintian(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.loadLevel2()
	src := t.TempDir()
	if err := h.env.Level2Source(ctx, "tepache-hello", src, []string{"trixie"}); err != nil {
		t.Fatalf("%v\n%s", err, h.errb.String())
	}
	build := func(lres *lint.Result, lerr error) (string, error) {
		h.env.Lint = func(_ context.Context, _ *config.Config, deb string) (*lint.Result, error) {
			if !strings.HasSuffix(deb, ".deb") {
				t.Errorf("lintian sobre %s", deb)
			}
			return lres, lerr
		}
		out := t.TempDir()
		return out, h.env.Level2BuildOne(ctx, "tepache-hello", "trixie", "amd64", 0, filepath.Join(src, "trixie"), out, Options{Disk: true})
	}

	out, err := build(&lint.Result{Overrides: []string{"O: tepache-hello: binary-without-manpage [usr/bin/tepache-hello]"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var hb HostedBuild
	b, _ := os.ReadFile(filepath.Join(out, "build.json"))
	if json.Unmarshal(b, &hb) != nil || hb.Lintian == nil || hb.Lintian.Result != "pass" || len(hb.Lintian.Overrides) != 1 {
		t.Errorf("build.json = %s", b)
	}

	for name, lerr := range map[string]error{
		"error de lintian": &report.Error{Stage: report.Lintian, Cause: "lintian encontró errores no cubiertos por overrides",
			Detail: []string{"E: tepache-hello: binary-without-manpage usr/bin/tepache-hello"}},
		"override prohibido": &report.Error{Stage: report.Lintian, Cause: "override de una etiqueta que no se puede silenciar",
			Detail: []string{"O: tepache-hello: copyright-without-copyright-notice"}},
	} {
		out, err := build(&lint.Result{}, lerr)
		var re *report.Error
		if err == nil || !strings.Contains(err.Error(), ": lintian:") {
			t.Errorf("%s: %v", name, err)
		} else if errorsAs(err, &re) && !strings.Contains(strings.Join(re.Detail, " "), "tepache-hello:") {
			t.Errorf("%s: falta la etiqueta en %+v", name, re)
		}
		if _, err := os.Stat(filepath.Join(out, "build.json")); err == nil {
			t.Errorf("%s: dejó build.json", name)
		}
	}
}
