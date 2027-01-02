package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"debfactory/internal/repo"
	"debfactory/internal/stats"
)

// stats atiende `stats collect|report|check` (specs/018-download-stats,
// contracts/cli.md). No necesita un repositorio de paquetes: solo <data> y su
// propia configuración.
func (a *app) stats(ctx context.Context, pos []string) error {
	if len(pos) != 1 {
		return usageError{"stats necesita una suborden: collect, report o check"}
	}
	if pos[0] != "report" && (a.opts.pkg != "" || a.opts.json) {
		return usageError{"--package y --json son de stats report"}
	}
	switch pos[0] {
	case "collect":
		return a.statsCollect(ctx)
	case "report":
		return a.statsReport(time.Now())
	case "check":
		return a.statsCheck(ctx)
	}
	return usageError{"orden de stats desconocida: " + pos[0]}
}

func (a *app) statsSource() (*stats.Config, stats.Source, error) {
	cfg, err := stats.LoadConfig(a.opts.statsConfig)
	if errors.Is(err, stats.ErrNotConfigured) {
		return nil, nil, err
	}
	if err != nil {
		return nil, nil, usageError{err.Error()}
	}
	token, err := statsToken(a.opts.tokenFile)
	if err != nil {
		return nil, nil, err
	}
	src, err := stats.NewCloudflare(cfg, statsAPI, token)
	return cfg, src, err
}

// statsAPI la cambian las pruebas.
var statsAPI = stats.CloudflareAPI

// statsToken lee el token de --token-file o de la credencial de systemd.
func statsToken(file string) (string, error) {
	if file == "" {
		dir := os.Getenv("CREDENTIALS_DIRECTORY")
		if dir == "" {
			return "", usageError{"falta el token: --token-file, o LoadCredential=token en el servicio"}
		}
		file = filepath.Join(dir, "token")
	} else if fi, err := os.Stat(file); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o077 != 0 {
		return "", usageError{fmt.Sprintf("%s lo pueden leer otros usuarios: chmod 600", file)}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", usageError{"no se pudo leer el token: " + err.Error()}
	}
	return string(data), nil
}

func (a *app) statsCollect(ctx context.Context) error {
	cfg, src, err := a.statsSource()
	if errors.Is(err, stats.ErrNotConfigured) {
		fmt.Fprintln(a.p.Out, err)
		return nil
	}
	if err != nil {
		return err
	}
	if err := cfg.CheckBackup(a.opts.siteConfig); err != nil {
		return usageError{err.Error()}
	}
	ix, err := stats.LoadIndex(stats.AuditPath(a.opts.data))
	if err != nil {
		return err
	}
	st := stats.NewStore(a.opts.data)
	c := &stats.Collector{Source: src, Store: st, Index: ix, Now: time.Now(), Log: func(s string) { fmt.Fprintln(a.p.Out, s) }}
	res, err := c.Collect(ctx)
	if res.Fixed > 0 {
		fmt.Fprintf(a.p.Out, "stats: %d días corregidos\n", res.Fixed)
	}
	backup := "sin copia: configura backup"
	if cfg.Backup != "" {
		backup = "copia al día"
		if berr := st.Backup(ctx, cfg.Backup); berr != nil {
			backup = "la copia falló"
			err = errors.Join(err, berr)
		}
	}
	fmt.Fprintf(a.p.Out, "stats: %d días recogidos, %d sin datos, %d pendientes; %s\n", res.Collected, res.NoData, res.Pending, backup)
	return err
}

func (a *app) statsCheck(ctx context.Context) error {
	_, src, err := a.statsSource()
	if err != nil {
		return err
	}
	l, err := src.Limits(ctx)
	if err != nil {
		return err
	}
	filter := "no"
	if l.CanFilter {
		filter = "sí"
	}
	fmt.Fprintf(a.p.Out, "conserva: %d días\nconsulta máxima: %d días, %d filas\nseparar APT: %s\n",
		int(l.Retention.Hours()/24), int(l.MaxDuration.Hours()/24), l.MaxRows, filter)
	return nil
}

func (a *app) statsReport(now time.Time) error {
	if a.opts.days < 1 {
		return usageError{"--days tiene que ser 1 o más"}
	}
	store := stats.NewStore(a.opts.data)
	var out interface{ WriteText(io.Writer) }
	if a.opts.pkg != "" {
		ix, err := stats.LoadIndex(stats.AuditPath(a.opts.data))
		if err != nil {
			return err
		}
		if !ix.Has(a.opts.pkg) {
			return usageError{fmt.Sprintf("%q nunca se publicó", a.opts.pkg)}
		}
		d, err := store.Detail(a.opts.pkg, a.opts.days, now, ix)
		if err != nil {
			return err
		}
		out = d
	} else {
		st, err := repo.ReadStateFile(stats.StatePath(a.opts.data))
		if err != nil {
			return err
		}
		r, err := store.Report(a.opts.days, now, st)
		if err != nil {
			return err
		}
		out = r
	}
	if a.opts.json {
		enc := json.NewEncoder(a.p.Out)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	out.WriteText(a.p.Out)
	return nil
}
