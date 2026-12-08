package build

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"debfactory/internal/manifest"
	"debfactory/internal/report"
	"debfactory/internal/supply"
)

// SupplyReview es el comentario de aviso de un PR que cambia la versión de
// un paquete (specs/009, research D13, FR-017, FR-018): diff determinista del
// fuente entre los tags de las dos versiones y Scorecard. Nunca bloquea: si
// Scorecard falla, sale como "no disponible".
func (e *Env) SupplyReview(ctx context.Context, name, from, to string) (string, error) {
	m, err := manifest.Validate(e.Root, e.Cfg, name)
	if err != nil {
		return "", err
	}
	fail := func(err error) error { return report.Wrap(err, report.Fetch, m.Name, to, "") }
	work, err := e.workDir(m.Name + "-review-")
	if err != nil {
		return "", fail(err)
	}
	defer os.RemoveAll(work)
	dirs := map[string]string{}
	for _, v := range []string{from, to} {
		mm := *m
		mm.Version = v
		tag, err := mm.RenderedTag()
		if err != nil {
			return "", fail(err)
		}
		url := m.TagArchiveURL(tag)
		tmp, _, err := e.Fetcher.Get(ctx, url, "")
		if err != nil {
			return "", fail(fmt.Errorf("%s: %v", url, err))
		}
		dir := filepath.Join(work, v)
		os.MkdirAll(dir, 0o755)
		out, err := exec.CommandContext(ctx, "tar", "-xzf", tmp, "-C", dir, "--strip-components=1", "--no-same-owner").CombinedOutput()
		os.Remove(tmp)
		if err != nil {
			return "", fail(fmt.Errorf("extraer %s: %v: %s", url, err, out))
		}
		dirs[v] = dir
	}
	d, err := supply.DiffTrees(dirs[from], dirs[to])
	if err != nil {
		return "", fail(err)
	}
	det := d.Markdown(m.Name, from, to)
	var sc *supply.Scorecard
	if e.Scorecard != nil && m.OnGitHub() {
		sc = e.Scorecard(ctx, m.Upstream)
	}
	return supply.ReviewMarkdown(det, sc, m.Upstream), nil
}
