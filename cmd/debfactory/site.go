package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"

	"debfactory/internal/repo"
	"debfactory/internal/site"
)

// site atiende `site export` (specs/011-site-app, contracts/cli.md): el
// archivo de datos de opentepache-site, que genera y sube el sitio web desde
// el repositorio opentepache/site.
func (a *app) site(_ context.Context, pos []string) error {
	if len(pos) == 0 {
		return usageError{"site necesita una suborden: export"}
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
