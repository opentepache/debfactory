// Package lint pasa lintian dentro de un contenedor, con la versión de
// lintian que fija la imagen (research D9).
package lint

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"debfactory/internal/config"
	"debfactory/internal/container"
	"debfactory/internal/report"
)

// Image es la imagen local con lintian.
const Image = "debfactory-lintian"

// imageMaxAge: la imagen se reconstruye (con lintian actualizado) cada semana.
const imageMaxAge = 7 * 24 * time.Hour

// dep5File es la revisión de lintian que parsea los .xml del fuente.
const dep5File = "/usr/share/lintian/lib/Lintian/Check/Debian/Copyright/Dep5.pm"

// dep5Patch corrige un fallo de lintian (specs/009): la revisión
// debian/copyright/dep5 parsea cada .xml del fuente con XML::LibXML
// expandiendo entidades, y un XML malicioso ("billion laughs", p. ej.
// test/recurse/lol_ep.xml de libxml2) la deja colgada para siempre. Solo lee
// /component/metadata_license, así que no necesita expandir entidades ni
// cargar DTD externos. La revisión sigue corriendo y no se silencia ninguna
// etiqueta (constitución VII). Si la línea ya no existe (lintian cambió), la
// imagen no se construye y hay que revisar el parche.
const dep5Patch = `RUN grep -q 'my $parser = XML::LibXML->new;' ` + dep5File + ` \
 && sed -i 's/my $parser = XML::LibXML->new;/my $parser = XML::LibXML->new(expand_entities => 0, load_ext_dtd => 0);/' ` + dep5File + ` \
 && grep -q 'expand_entities => 0, load_ext_dtd => 0' ` + dep5File + "\n"

func dockerfile(base string) string {
	return "FROM " + base + "\n" +
		"RUN " + container.AptRetry("apt-get update && apt-get install -y lintian") + " && rm -rf /var/lib/apt/lists/*\n" +
		dep5Patch
}

// Result son las etiquetas que informó lintian.
type Result struct {
	Errors   []string // líneas "E: …"
	Warnings []string // líneas "W: …"
	// Overrides son las etiquetas silenciadas por un override (líneas "O: …"
	// de --show-overrides; specs/010, FR-015).
	Overrides []string
}

// Run pasa lintian a un .deb, sin red y con el .deb en solo lectura. Los
// overrides declarados ya van dentro del paquete; falla si lintian sale con
// error según config.lintian.fail_on.
// FalsePositive es un falso positivo verificado declarado en el manifiesto
// (etiqueta y ruta del archivo; constitución VII).
type FalsePositive struct{ Tag, Path string }

type fpKey struct{}

// WithFalsePositives lleva en ctx los falsos positivos verificados del paquete
// que se pasa a lintian: evaluate acepta silenciar esas etiquetas (de
// lintian.false_positive_tags) solo en esas rutas.
func WithFalsePositives(ctx context.Context, fps []FalsePositive) context.Context {
	return context.WithValue(ctx, fpKey{}, fps)
}

func falsePositives(ctx context.Context) []FalsePositive {
	fps, _ := ctx.Value(fpKey{}).([]FalsePositive)
	return fps
}

// Embedded es una biblioteca embebida declarada en el manifiesto (nombre que
// da lintian y ruta del archivo; constitución VII, 1.16.0).
type Embedded struct{ Library, Path string }

type embKey struct{}

// WithEmbedded lleva en ctx las bibliotecas embebidas declaradas del paquete:
// evaluate acepta silenciar embedded-library solo para esa biblioteca (de
// lintian.embedded_libraries) en esa ruta.
func WithEmbedded(ctx context.Context, es []Embedded) context.Context {
	return context.WithValue(ctx, embKey{}, es)
}

func embedded(ctx context.Context) []Embedded {
	es, _ := ctx.Value(embKey{}).([]Embedded)
	return es
}

func Run(ctx context.Context, cfg *config.Config, deb string) (*Result, error) {
	if err := container.EnsureImage(ctx, Image, dockerfile(cfg.Lintian.Image), "", imageMaxAge); err != nil {
		return nil, report.Newf(report.Lintian, "no se pudo preparar la imagen de lintian: %v", err)
	}
	abs, err := filepath.Abs(deb)
	if err != nil {
		return nil, err
	}
	limit := cfg.Lintian.TimeoutOrDefault()
	res, err := container.Run(ctx, container.Opts{
		Image:    Image,
		Network:  "none",
		ReadOnly: true,
		Tmpfs:    []string{"/tmp"},
		Env:      []string{"HOME=/tmp", "TMPDIR=/tmp"},
		Mounts:   []container.Mount{{Src: filepath.Dir(abs), Dst: "/work", ReadOnly: true}},
		// El límite va dentro del contenedor: vale aunque este proceso muera.
		Cmd: []string{"timeout", "--kill-after=30s", fmt.Sprintf("%ds", int(limit.Seconds())),
			"lintian", "--fail-on", cfg.Lintian.FailOn, "--show-overrides", "--no-cfg", "/work/" + filepath.Base(abs)},
	})
	if err != nil {
		return nil, report.Newf(report.Lintian, "%v", err)
	}
	if res.ExitCode == 124 || res.ExitCode == 137 {
		return nil, report.Newf(report.Lintian, "lintian superó el límite de %s (lintian.timeout) con %s",
			limit, filepath.Base(abs))
	}
	r := parse(res.Stdout)
	if err := evaluate(cfg, r, falsePositives(ctx), embedded(ctx)); err != nil {
		return r, err
	}
	if res.ExitCode == 0 {
		return r, nil
	}
	detail := append(append([]string{}, r.Errors...), r.Warnings...)
	cause := "lintian encontró errores no cubiertos por overrides"
	if len(r.Errors) == 0 && cfg.Lintian.FailOn == "error" {
		cause = "lintian falló"
		detail = container.TailLines(append(res.Stdout, res.Stderr...), 15)
	}
	return r, &report.Error{Stage: report.Lintian, Cause: cause, Detail: detail}
}

func parse(out []byte) *Result {
	r := &Result{}
	for _, l := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(l, "E: "):
			r.Errors = append(r.Errors, l)
		case strings.HasPrefix(l, "W: "):
			r.Warnings = append(r.Warnings, l)
		case strings.HasPrefix(l, "O: "):
			r.Overrides = append(r.Overrides, l)
		}
	}
	return r
}

// Tag devuelve la etiqueta de una línea de lintian ("E: pkg: tag info" o
// "O: pkg source: tag info").
func Tag(line string) string {
	_, rest, ok := strings.Cut(line, ": ")
	if !ok {
		return ""
	}
	_, rest, ok = strings.Cut(rest, ": ")
	if !ok {
		return ""
	}
	tag, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
	return tag
}

// evaluate aplica la política de overrides (constitución VII, FR-015): una
// etiqueta de seguridad, licencia o copyright silenciada por un override, en
// un .deb o en un paquete fuente, sigue fallando (el override se ignora),
// salvo un falso positivo verificado: etiqueta de lintian.false_positive_tags
// declarada en el manifiesto para esa misma ruta (constitución 1.13.0), o
// una biblioteca embebida declarada: embedded-library de una biblioteca de
// lintian.embedded_libraries en la ruta declarada (constitución 1.16.0).
func evaluate(cfg *config.Config, r *Result, fps []FalsePositive, es []Embedded) error {
	var bad []string
	for _, l := range r.Overrides {
		t := Tag(l)
		if t == "" || cfg.Lintian.Overridable(t) || verifiedFalsePositive(cfg, l, t, fps) || declaredEmbedded(cfg, l, t, es) {
			continue
		}
		bad = append(bad, l)
	}
	if len(bad) == 0 {
		return nil
	}
	return &report.Error{Stage: report.Lintian,
		Cause:  "override de una etiqueta que no se puede silenciar (seguridad, licencia o copyright): se ignora y falla",
		Detail: bad}
}

// verifiedFalsePositive indica que la línea O: es un falso positivo declarado:
// la etiqueta admite la excepción y coincide con una entrada del manifiesto
// para la misma ruta ("[usr/bin/x]" en la salida de lintian).
func verifiedFalsePositive(cfg *config.Config, line, tag string, fps []FalsePositive) bool {
	if !cfg.Lintian.FalsePositiveAllowed(tag) {
		return false
	}
	for _, fp := range fps {
		if fp.Tag == tag && strings.Contains(line, "["+strings.TrimPrefix(fp.Path, "/")+"]") {
			return true
		}
	}
	return false
}

// declaredEmbedded indica que la línea O: es una biblioteca embebida declarada:
// "embedded-library <biblioteca> [<ruta>]" con la biblioteca en
// lintian.embedded_libraries y la misma biblioteca y ruta del manifiesto.
func declaredEmbedded(cfg *config.Config, line, tag string, es []Embedded) bool {
	if tag != "embedded-library" {
		return false
	}
	for _, e := range es {
		if _, ok := cfg.Lintian.EmbeddedPattern(e.Library); !ok {
			continue
		}
		if strings.Contains(line, " embedded-library "+e.Library+" ["+strings.TrimPrefix(e.Path, "/")+"]") {
			return true
		}
	}
	return false
}
