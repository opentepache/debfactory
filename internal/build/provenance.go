package build

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"

	"debfactory/internal/fetch"
	"debfactory/internal/manifest"
	"debfactory/internal/report"
	"debfactory/internal/supply"
)

// ProvenanceVerified es el valor del lockfile para un archivo con procedencia
// de upstream verificada (cada tipo publicado: SLSA y release de GitHub).
const ProvenanceVerified = "verified"

// provFile es un archivo de upstream ya descargado y verificado por sha256.
type provFile struct{ path, sha string }

// checkProvenance verifica la procedencia de upstream de cada archivo
// (FR-016, research D11). locked son los valores del lockfile (nil en lock):
// un archivo que el lockfile da por verificado MUST seguir teniendo
// procedencia válida (no se puede degradar quitando la atestación). Devuelve
// los valores para el lockfile y el resumen para supply.json.
//
// building distingue un build de lock: en un build, si la API de GitHub no
// responde (p. ej. límite de peticiones) y el lockfile no registra esa
// procedencia como verificada, se sigue con un aviso; si la registra, falla.
// Una atestación que no verifica falla siempre.
func (e *Env) checkProvenance(ctx context.Context, m *manifest.Manifest, files map[string]provFile,
	locked map[string]string, building bool) (map[string]string, *supply.Provenance, error) {
	fail := func(err error) error { return report.Wrap(err, report.Provenance, m.Name, m.Version, "") }
	if !m.OnGitHub() {
		// Fuera de GitHub no hay atestaciones: la verificación es la firma o
		// los checksums de upstream (la validación exige signing si el
		// artefacto no sale de un release de la forja).
		return nil, &supply.Provenance{}, nil
	}
	tag, err := m.RenderedTag()
	if err != nil {
		return nil, nil, fail(err)
	}
	want := supply.TagOrigin(tag)
	if o := m.Provenance; o != nil {
		want = supply.AttestOrigin{Tag: tag, Ref: o.Ref, Workflow: o.Workflow}
	}
	check := e.Provenance
	if check == nil {
		gh := e.GitHub
		if gh == nil {
			gh = &fetch.GitHub{} // API pública, sin token
		}
		a := &supply.Attestor{List: gh.Attestations, RepoID: gh.RepoID}
		check = a.Check
	}
	urls := make([]string, 0, len(files))
	for u := range files {
		urls = append(urls, u)
	}
	sort.Strings(urls)
	out := map[string]string{}
	sum := &supply.Provenance{}
	for _, u := range urls {
		f := files[u]
		p, err := check(ctx, m.Upstream, want, f.path, f.sha)
		var pe *supply.ProvenanceError
		if err != nil && building && !errors.As(err, &pe) && locked[u] != ProvenanceVerified {
			e.Out.Line("%s %s: aviso: no se pudo consultar la procedencia de upstream (%v); el lockfile no la exige", m.Name, m.Version, err)
			continue
		}
		if err != nil {
			return nil, nil, fail(err)
		}
		if p.Present {
			sum.Present = true
			sum.Count += p.Count
			sum.Kinds = mergeKinds(sum.Kinds, p.Kinds)
		}
		if p.OK {
			out[u] = ProvenanceVerified
		} else if locked[u] == ProvenanceVerified {
			return nil, nil, fail(fmt.Errorf("%s tenía procedencia verificada en el lockfile y ya no la tiene", u))
		}
	}
	sum.OK = sum.Present && len(out) > 0
	if len(out) == 0 {
		out = nil
	}
	return out, sum, nil
}

// mergeKinds une los tipos de procedencia verificados, sin repetir y en el
// orden de supply (slsa, release).
func mergeKinds(have, add []string) []string {
	var out []string
	for _, k := range []string{supply.KindSLSA, supply.KindRelease} {
		if slices.Contains(have, k) || slices.Contains(add, k) {
			out = append(out, k)
		}
	}
	return out
}

// newSupplyReport arranca el informe de cadena de suministro (data-model §7)
// con lo ya verificado: la firma fijada (si upstream firma) y la procedencia.
func newSupplyReport(m *manifest.Manifest, arch string, prov *supply.Provenance) *supply.Report {
	r := &supply.Report{Package: m.Name, Version: m.Version, Arch: arch, Signature: supply.SignatureReport{Type: "none"}}
	if m.Signing != nil {
		r.Signature = supply.SignatureReport{Type: m.Signing.Kind(), OK: true}
	}
	if prov != nil {
		r.Provenance = *prov
	}
	return r
}

// writeSupply escribe el informe en dist/<name> (vía work, como el resto de
// dist/: solo llega cuando todo pasó).
func (e *Env) writeSupply(r *supply.Report, name, work string) error {
	if r == nil {
		return nil
	}
	tmp := filepath.Join(work, name)
	if err := r.Write(tmp); err != nil {
		return err
	}
	return e.copyDist(tmp, name)
}
