package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"debfactory/internal/repo"
	"debfactory/internal/site"
)

// site atiende `site export` (specs/011-site-app, contracts/cli.md): el
// archivo de datos de opentepache-site, que genera y sube el sitio web desde
// el repositorio opentepache/site.
func (a *app) site(ctx context.Context, pos []string) error {
	if len(pos) == 0 {
		return usageError{"site necesita una suborden: export o distro"}
	}
	if pos[0] == "distro" {
		if len(pos) != 1 {
			return usageError{"site distro no admite argumentos"}
		}
		return a.siteDistro(ctx, time.Now())
	}
	if pos[0] != "export" {
		return usageError{"orden de site desconocida: " + pos[0] + " (el sitio lo genera opentepache-site)"}
	}
	if len(pos) != 1 {
		return usageError{"site export no admite argumentos"}
	}
	e, err := a.repoEnv()
	if err != nil {
		return err
	}
	statePath := a.opts.state
	if statePath == "" {
		statePath = filepath.Join(a.opts.root, repo.StateFile)
	}
	st, err := repo.ReadStateFile(statePath)
	if err != nil {
		return err
	}
	// En <data>/site/site.json, con <data>/lock tomado mientras se lee la
	// generación y se escribe, para que la aplicación nunca lea uno a medias
	// ni de otra generación; con --out, donde se pida y sin bloqueo.
	if a.opts.out == "" {
		release, err := repo.Acquire(e.DataDir)
		if err != nil {
			return err
		}
		defer release()
	}
	m, err := site.FromData(a.cfg, a.opts.root, st, e.DataDir, func(s string) { fmt.Fprintln(a.p.Err, s) })
	if err != nil {
		return err
	}
	if a.opts.out == "-" {
		js, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			return err
		}
		_, err = a.p.Out.Write(append(js, '\n'))
		return err
	}
	path := a.opts.out
	if path == "" {
		path = site.DataPath(e.DataDir)
	}
	if err := site.Export(m, path); err != nil {
		return err
	}
	fmt.Fprintf(a.p.Out, "site: serial %d exportado en %s\n", m.Serial, path)
	return nil
}

// siteDistro atiende `site distro` (specs/021-package-pages): consulta qué
// versión de cada paquete traen Debian y Ubuntu y la guarda en
// <data>/site/distro.json, que lee site export. No necesita un repositorio de
// paquetes: las suites y los nombres salen del último site.json. Va aparte de
// la publicación para que un fallo de red nunca la detenga (FR-008).
func (a *app) siteDistro(ctx context.Context, now time.Time) error {
	data, err := os.ReadFile(site.DataPath(a.opts.data))
	if err != nil {
		return fmt.Errorf("site distro necesita un site.json exportado: %w", err)
	}
	var m site.Model
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("site.json: %w", err)
	}
	var names []string
	for _, p := range m.Packages {
		names = append(names, p.Name)
	}
	path := site.DistroPath(a.opts.data)
	d, err := site.ReadDistro(path)
	if err != nil {
		return err
	}
	// Los datos de la distribución que respondió se guardan aunque falle la otra.
	uerr := site.UpdateDistro(ctx, &http.Client{Timeout: time.Minute}, d, m.Repo.Suites, names, now)
	if err := site.WriteDistro(d, path); err != nil {
		return err
	}
	fmt.Fprintf(a.p.Out, "site distro: %d de %d paquetes están en alguna distribución (debian %s, ubuntu %s)\n",
		len(d.Packages), len(names), checkedOr(d.Checked["debian"]), checkedOr(d.Checked["ubuntu"]))
	return uerr
}

func checkedOr(s string) string {
	if s == "" {
		return "sin datos"
	}
	return s
}
