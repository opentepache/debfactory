package ci

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"debfactory/internal/forge"
	"debfactory/internal/report"
)

const (
	// artifactWorkers son las descargas a la vez. actions/download-artifact
	// empieza todas juntas (172 en la ejecución que falló) y una sola conexión
	// perdida tumba el paso.
	artifactWorkers = 4
	// artifactTimeout es el plazo de cada intento de descarga.
	artifactTimeout = 10 * time.Minute
	// artifactMaxSize es lo máximo que puede ocupar un artefacto extraído.
	artifactMaxSize = 4 << 30
)

var artifactName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// DownloadArtifacts es `ci artifacts --artifacts DIR`: baja los artefactos de
// los jobs hospedados de esta ejecución a DIR/<artefacto>/, pocos a la vez y
// con reintentos. No los da por buenos: cada archivo se verifica después con
// su atestación (accept).
func (r *Runner) DownloadArtifacts(ctx context.Context, o Options) error {
	if o.Artifacts == "" || r.Env.RunID == "" {
		return &InputError{"ci artifacts necesita --artifacts DIR y GITHUB_RUN_ID"}
	}
	r.setStage(report.Inputs)
	if err := os.MkdirAll(o.Artifacts, 0o755); err != nil {
		return err
	}
	start := time.Now()
	retry := r.retry()
	gh, err := r.forge()
	if err != nil {
		return err
	}
	var arts []forge.Artifact
	if err := retry.Do(ctx, "lista de artefactos", func(ctx context.Context) (err error) {
		arts, err = gh.RunArtifacts(ctx, r.Env.RunID)
		return err
	}); err != nil {
		return report.Newf(report.Inputs, "%v", err)
	}
	var size int64
	for _, a := range arts {
		if !artifactName.MatchString(a.Name) {
			return report.Newf(report.Inputs, "nombre de artefacto no válido: %q", a.Name)
		}
		if a.Expired {
			return report.Newf(report.Inputs, "el artefacto %s caducó: hay que repetir la ejecución completa", a.Name)
		}
		size += a.Size
	}

	// El primer error detiene las demás descargas.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	jobs := make(chan forge.Artifact)
	var wg sync.WaitGroup
	for range artifactWorkers {
		// Un cliente por trabajador: anota el límite de peticiones y no
		// admite uso concurrente.
		gh, err := r.forge()
		if err != nil {
			return err
		}
		wg.Go(func() {
			for a := range jobs {
				err := retry.Do(ctx, a.Name, func(ctx context.Context) error {
					ctx, stop := context.WithTimeout(ctx, artifactTimeout)
					defer stop()
					return fetchArtifact(ctx, gh, a, o.Artifacts)
				})
				if err != nil {
					cancel(report.Newf(report.Inputs, "artefacto %s: %v", a.Name, err))
				}
			}
		})
	}
send:
	for _, a := range arts {
		select {
		case jobs <- a:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	if err := context.Cause(ctx); err != nil {
		return err
	}
	r.Out.Line("ci: %d artefactos (%d MB) descargados en %s", len(arts), size/1e6, time.Since(start).Round(time.Second))
	return nil
}

// retry es la política de las consultas del job publish; cada espera se dice.
func (r *Runner) retry() forge.Retry {
	if r.Retry != nil {
		return *r.Retry
	}
	var mu sync.Mutex
	return forge.DefaultRetry(func(s string) {
		mu.Lock()
		defer mu.Unlock()
		r.Out.Line("ci: %s", s)
	})
}

// fetchArtifact baja un artefacto, comprueba su digest y lo extrae en
// dir/<nombre>. El directorio final solo aparece completo.
func fetchArtifact(ctx context.Context, gh *forge.Client, a forge.Artifact, dir string) error {
	f, err := os.CreateTemp(dir, ".zip-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h := sha256.New()
	if err := gh.DownloadArtifact(ctx, a.ID, io.MultiWriter(f, h)); err != nil {
		return err
	}
	if got := "sha256:" + hex.EncodeToString(h.Sum(nil)); a.Digest != "" && got != a.Digest {
		return fmt.Errorf("el zip no es el que declara GitHub (%s, se esperaba %s)", got, a.Digest)
	}
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, ".dir-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := unzipArtifact(f, size, tmp, artifactMaxSize); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, a.Name)
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// unzipArtifact extrae en dir solo archivos y directorios normales con rutas
// dentro de dir, hasta limit bytes en total.
func unzipArtifact(r io.ReaderAt, size int64, dir string, limit int64) error {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return fmt.Errorf("zip ilegible: %w", err)
	}
	for _, e := range zr.File {
		name := strings.TrimSuffix(e.Name, "/")
		if !filepath.IsLocal(name) || strings.Contains(name, `\`) {
			return fmt.Errorf("ruta no permitida en el zip: %q", e.Name)
		}
		dst := filepath.Join(dir, name)
		if e.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			continue
		}
		if !e.Mode().IsRegular() {
			return fmt.Errorf("%q no es un archivo normal", e.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		n, err := unzipFile(e, dst, limit)
		if err != nil {
			return fmt.Errorf("%s: %w", e.Name, err)
		}
		limit -= n
	}
	return nil
}

func unzipFile(e *zip.File, dst string, limit int64) (int64, error) {
	in, err := e.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if err == nil && n > limit {
		err = errors.New("el artefacto extraído es demasiado grande")
	}
	return n, errors.Join(err, out.Close())
}
