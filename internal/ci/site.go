package ci

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"debfactory/internal/repo"
	"debfactory/internal/report"
	"debfactory/internal/site"
	reposync "debfactory/internal/sync"
)

// site es el paso final de ci main, ci retire y ci refresh
// (specs/006-repo-website, research D5): genera el sitio web desde la
// generación vigente con el estado de referencia del checkout y lo sube a
// ci.destination. Corre también cuando no hay nada que publicar, para subir
// los cambios que solo tocan el sitio y reparar un sitio atrasado. Un fallo se
// notifica (etapa site) y hace terminar la ejecución con error, pero nunca
// revierte ni bloquea lo ya publicado (FR-013).
func (x *run) site(ctx context.Context) {
	if !x.Cfg.Site.Enabled {
		return
	}
	x.setStage(report.Site)
	if err := x.siteUpload(ctx); err != nil {
		x.failErr(ctx, err, report.Site, "", "")
		return
	}
	x.notify.StagePassed(ctx, report.Site)
}

func (x *run) siteUpload(ctx context.Context) error {
	cur, err := repo.Current(x.dataDir())
	if err != nil {
		return report.Newf(report.Site, "%v", err)
	}
	if cur == nil {
		x.Out.Line("site: no hay ninguna generación publicada; nada que generar")
		return nil
	}
	// prepare dejó en el checkout el estado de referencia (que puede venir de
	// un PR de estado sin integrar) y publish/retire lo actualizaron.
	st, err := repo.ReadState(x.Root)
	if err != nil {
		return err
	}
	if x.Cfg.Site.App != "" {
		if err := x.siteExport(st); err != nil {
			return err
		}
		return runSiteApp(ctx, x.Cfg.Site.App, x.dataDir(), func(s string) { x.Out.Line("%s", s) })
	}
	m, err := site.FromData(x.Cfg, x.Root, st, x.dataDir(), func(s string) { x.Out.Line("%s", s) })
	if err != nil {
		return err
	}
	if TestHookSite != nil {
		if err := TestHookSite(); err != nil {
			return err
		}
	}
	dir, err := site.BuildDigest(m, filepath.Join(x.dataDir(), "site"))
	if err != nil {
		return err
	}
	dest := x.Cfg.CI.Destination
	res, err := reposync.SyncSite(ctx, x.Repo, dest, dir, m.Serial, false)
	if err != nil {
		return err
	}
	if res.Unchanged {
		x.Out.Event("site", map[string]any{"serial": m.Serial, "unchanged": true},
			fmt.Sprintf("site: serial %d sin cambios; nada que subir", m.Serial))
		return nil
	}
	pages, largest := pageStats(dir)
	x.Out.Event("site", map[string]any{"serial": m.Serial, "pages": pages, "uploaded": res.Uploaded, "deleted": res.Deleted},
		fmt.Sprintf("site: serial %d, %d páginas, %d KB la mayor; %s: subidas %d, borradas %d",
			m.Serial, pages, (largest+1023)/1024, dest, res.Uploaded, res.Deleted))
	return nil
}

// TestHookSite, si no es nil, se llama antes de generar el sitio; solo lo
// usan los tests para simular un fallo del paso site.
var TestHookSite func() error

func pageStats(dir string) (pages, largest int) {
	names, _ := site.Files(dir)
	for _, n := range names {
		if !strings.HasSuffix(n, ".html") {
			continue
		}
		pages++
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(n))); err == nil && int(info.Size()) > largest {
			largest = int(info.Size())
		}
	}
	return pages, largest
}

// siteExport escribe <data>/site/site.json (specs/011-site-app, research D2)
// con <data>/lock tomado, y lo suelta antes de ejecutar la aplicación, que lo
// toma ella misma (D4). Mientras tanto, <data>/ci/lock impide que empiece
// otra ejecución del flujo.
func (x *run) siteExport(st *repo.State) error {
	release, err := repo.Acquire(x.dataDir())
	if err != nil {
		return err
	}
	defer release()
	m, err := site.FromData(x.Cfg, x.Root, st, x.dataDir(), func(s string) { x.Out.Line("%s", s) })
	if err != nil {
		return err
	}
	if TestHookSite != nil {
		if err := TestHookSite(); err != nil {
			return err
		}
	}
	return site.Export(m, site.DataPath(x.dataDir()))
}

// Límites de la ejecución de opentepache-site (contracts/cli.md): las
// pruebas los acortan.
var (
	siteAppTimeout = 15 * time.Minute
	siteBusyWait   = 10 * time.Second // entre reintentos con el código 3
	siteBusyFor    = 2 * time.Minute  // reintentos como máximo
	// siteAppWaitDelay es cuánto se espera la salida de los hijos de una
	// aplicación ya terminada o matada.
	siteAppWaitDelay = 5 * time.Second
)

// siteBusy es el código de salida de opentepache-site con <data>/lock
// tomado: el temporizador está subiendo el mismo site.json (research D4).
const siteBusy = 3

// runSiteApp ejecuta `<app> publish --data <dataDir>` con un entorno mínimo
// (sin tokens de GitHub ni GNUPGHOME; research D5) y copia su salida a line.
// Con el código 3 reintenta cada siteBusyWait durante siteBusyFor. Cualquier
// otro fallo es un error de la etapa site con la última línea de stderr.
func runSiteApp(ctx context.Context, app, dataDir string, line func(string)) error {
	deadline := time.Now().Add(siteBusyFor)
	for {
		code, last, err := execSiteApp(ctx, app, dataDir, line)
		switch {
		case err != nil:
			return report.Newf(report.Site, "%v", err)
		case code == 0:
			return nil
		case code == siteBusy && time.Now().Before(deadline):
			line(fmt.Sprintf("site: opentepache-site encontró una operación en curso; reintento en %s", siteBusyWait))
			select {
			case <-ctx.Done():
				return report.Newf(report.Site, "%v", ctx.Err())
			case <-time.After(siteBusyWait):
			}
			continue
		}
		if last == "" {
			last = fmt.Sprintf("terminó con el código %d", code)
		}
		return report.Newf(report.Site, "opentepache-site (código %d): %s", code, last)
	}
}

// execSiteApp ejecuta la aplicación una vez. err es un fallo al ejecutarla
// (binario ausente, límite de tiempo); code y last, su código de salida y su
// última línea de stderr.
func execSiteApp(ctx context.Context, app, dataDir string, line func(string)) (code int, last string, err error) {
	ctx, cancel := context.WithTimeout(ctx, siteAppTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, app, "publish", "--data", dataDir)
	cmd.Env = siteAppEnv()
	// Al vencer el límite se mata la aplicación; sin WaitDelay, un hijo suyo
	// (rclone) con la salida abierta haría esperar a Run.
	cmd.WaitDelay = siteAppWaitDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	for _, l := range strings.Split(strings.TrimRight(stderr.String(), "\n"), "\n") {
		if l != "" {
			line(l)
			last = l
		}
	}
	for _, l := range strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n") {
		if l != "" {
			line(l)
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		return 0, last, fmt.Errorf("opentepache-site no terminó en %s", siteAppTimeout)
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return exitErr.ExitCode(), last, nil
	}
	if runErr != nil {
		return 0, last, fmt.Errorf("opentepache-site: %v", runErr)
	}
	return 0, last, nil
}

// siteAppEnv es el entorno de la aplicación: solo PATH, HOME, LANG, TZ y
// RCLONE_CONFIG, la ruta de la configuración de rclone de dfpub
// (/srv/debfactory/rclone/rclone.conf; research D5).
func siteAppEnv() []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "LANG", "TZ", "RCLONE_CONFIG"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
