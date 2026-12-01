package ci

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"debfactory/internal/fetch"
	"debfactory/internal/installtest"
	"debfactory/internal/lock"
	"debfactory/internal/manifest"
	"debfactory/internal/repo"
	"debfactory/internal/site"
	"debfactory/internal/supply"
)

// Provenance es provenance.json de una versión publicada (specs/009,
// data-model §8, research D18): lo que cualquiera necesita para saber de
// dónde salió cada .deb y comprobarlo con `debfactory verify`.
type Provenance struct {
	Package        string       `json:"package"`
	Repository     string       `json:"repository"` // repositorio de paquetes (manifiesto y lockfile)
	Version        string       `json:"version"`
	Level          int          `json:"level"`
	Upstream       ProvUpstream `json:"upstream"`
	ManifestCommit string       `json:"manifest_commit"`
	RunURL         string       `json:"run_url,omitempty"`
	// Run es el run de GitHub Actions que compiló y atestó (modo hosted):
	// `debfactory verify` exige atestaciones de exactamente ese run.
	Run          *supply.Run       `json:"run,omitempty"`
	Attestations []ProvAttestation `json:"attestations"`
	Buildinfo    []string          `json:"buildinfo,omitempty"`
	Tests        []ProvTest        `json:"tests"`
	AuditSeq     int               `json:"audit_seq"`
	// ExtendSeqs son las entradas extend de la auditoría de cada ampliación
	// (specs/010, data-model §8); AuditSeq sigue siendo la publicación.
	ExtendSeqs   []int           `json:"extend_seqs,omitempty"`
	VerifiedByPC ProvVerified    `json:"verified_by_pc"`
	Supply       []supply.Report `json:"supply,omitempty"`
}

// ProvUpstream son los archivos de upstream y su verificación.
type ProvUpstream struct {
	Files map[string]string `json:"files"` // URL -> sha256 (lockfile)
}

// ProvAttestation es un .deb publicado, su digest y dónde ver su atestación.
type ProvAttestation struct {
	Suite    string `json:"suite,omitempty"` // nivel 2: la suite del .deb
	Arch     string `json:"arch"`
	Subject  string `json:"subject"`
	Digest   string `json:"digest"`
	RekorURL string `json:"rekor_url,omitempty"`
	// Run es el run que compiló y atestó este .deb, si no es el de nivel
	// superior (ampliación; specs/010, data-model §8).
	Run *supply.Run `json:"run,omitempty"`
}

// ProvTest es el resultado de la prueba de una suite y arquitectura.
type ProvTest struct {
	Suite  string `json:"suite"`
	Arch   string `json:"arch"`
	Status string `json:"status"`
	// Run es el run que hizo esta prueba, si no es el de nivel superior.
	Run *supply.Run `json:"run,omitempty"`
}

// ProvVerified dice qué comprobó la PC antes de firmar (research D17).
type ProvVerified struct {
	Mode          string `json:"mode"` // hosted (GitHub compila, la PC verifica) | local (todo en la PC)
	Attestations  bool   `json:"attestations"`
	Lintian       bool   `json:"lintian"`
	RebuildLevel1 bool   `json:"rebuild_level1,omitempty"`
	TwoVariants   bool   `json:"two_variants,omitempty"`
	SmokeAMD64    bool   `json:"smoke_amd64"`
}

// RekorURL es la búsqueda de un digest en el registro de transparencia.
func RekorURL(digest string) string { return "https://search.sigstore.dev/?hash=" + digest }

// ProvenancePath es la ruta de provenance.json de una versión en <data>.
func ProvenancePath(data, pkg, version string) string {
	return site.ProvenanceFile(data, pkg, version)
}

// BuildProvenance reúne provenance.json de una versión ya publicada desde el
// manifiesto, el lockfile, el estado y los informes de dist/.
func BuildProvenance(root string, m *manifest.Manifest, lk *lock.File, p repo.Published, commit, runURL string,
	seq int, run *supply.Run) (*Provenance, error) {
	hosted := run != nil
	entry := lk.Versions[m.Version]
	if entry == nil {
		return nil, fmt.Errorf("el lockfile no tiene %s", m.Version)
	}
	pv := &Provenance{Package: m.Name, Version: p.Version, Level: 1, ManifestCommit: commit, RunURL: runURL,
		AuditSeq: seq, Upstream: ProvUpstream{Files: map[string]string{}}, Attestations: []ProvAttestation{}, Tests: []ProvTest{}}
	pv.VerifiedByPC = ProvVerified{Mode: "local", Lintian: true, SmokeAMD64: true}
	if hosted {
		pv.VerifiedByPC.Mode, pv.VerifiedByPC.Attestations = "hosted", true
		pv.Run = run
	}
	dist := filepath.Join(root, "dist")
	att := func(suite, arch, file, digest string) {
		a := ProvAttestation{Suite: suite, Arch: arch, Subject: file, Digest: digest}
		if hosted {
			a.RekorURL = RekorURL(digest)
		}
		pv.Attestations = append(pv.Attestations, a)
	}
	tests := func(base string) {
		b, err := os.ReadFile(filepath.Join(dist, base+".test.json"))
		if err != nil {
			return
		}
		var tr installtest.Report
		if json.Unmarshal(b, &tr) != nil {
			return
		}
		for _, r := range tr.Results {
			pv.Tests = append(pv.Tests, ProvTest{Suite: r.Suite, Arch: tr.Arch, Status: r.Status})
		}
	}
	readSupply := func(name string) {
		var r supply.Report
		if b, err := os.ReadFile(filepath.Join(dist, name)); err == nil && json.Unmarshal(b, &r) == nil {
			pv.Supply = append(pv.Supply, r)
		}
	}
	if !p.Level2() {
		pv.VerifiedByPC.RebuildLevel1 = hosted
		for arch, sha := range p.Debs {
			if u, err := m.RenderURL(m.Artifact.URL, arch); err == nil {
				pv.Upstream.Files[u] = entry.Artifacts[arch]
			}
			att("", arch, m.DebBase(arch)+".deb", sha)
			tests(m.DebBase(arch))
			readSupply(m.DebBase(arch) + ".supply.json")
		}
	} else {
		pv.Level, pv.VerifiedByPC.TwoVariants = 2, true
		if u, err := m.RenderURL(m.Source.URL, ""); err == nil {
			pv.Upstream.Files[u] = entry.SourceSHA256
		}
		for _, su := range p.Suites {
			b := p.Builds[su]
			for arch, sha := range b.Debs {
				base := fmt.Sprintf("%s_%s_%s", m.Name, b.Version, arch)
				att(su, arch, base+".deb", sha)
				pv.Buildinfo = append(pv.Buildinfo, base+".buildinfo")
				tests(base)
			}
		}
		readSupply(m.Name + "_" + m.Version + ".supply.json")
	}
	sort.Slice(pv.Attestations, func(i, j int) bool { return pv.Attestations[i].Subject < pv.Attestations[j].Subject })
	sort.Strings(pv.Buildinfo)
	sort.Slice(pv.Tests, func(i, j int) bool {
		if pv.Tests[i].Suite != pv.Tests[j].Suite {
			return pv.Tests[i].Suite < pv.Tests[j].Suite
		}
		return pv.Tests[i].Arch < pv.Tests[j].Arch
	})
	return pv, nil
}

// WriteProvenance guarda provenance.json en <data> y devuelve su sha256, que
// queda en la entrada de auditoría (versionada en la rama de estado).
func WriteProvenance(data string, pv *Provenance) (string, error) {
	b, err := json.MarshalIndent(pv, "", "  ")
	if err != nil {
		return "", err
	}
	b = append(b, '\n')
	path := ProvenancePath(data, pv.Package, pv.Version)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return "", err
	}
	return fetch.SHA256(b), nil
}

// provenance genera provenance.json de cada versión publicada o ampliada en
// esta ejecución y deja su sha256 en la entrada de auditoría, con el número
// de entrada que le dará AppendAudit.
func (x *run) provenance(entries []Entry, st *repo.State, commit string) error {
	if x.Repo == nil || x.Repo.DataDir == "" {
		return nil
	}
	_, old, err := ReadAudit(x.Root)
	if err != nil {
		return err
	}
	for i := range entries {
		e := &entries[i]
		p, ok := st.Find(e.Package, e.Version)
		if !ok {
			continue
		}
		m, err := manifest.Validate(x.Root, x.Cfg, e.Package)
		if err != nil {
			return err
		}
		lk, err := lock.Read(x.Root, e.Package)
		if err != nil {
			return err
		}
		run := ""
		if e.Run != nil {
			run = *e.Run
		}
		var hostedRun *supply.Run
		if x.accept != nil {
			r := x.accept.Run
			hostedRun = &r
		}
		pv, err := BuildProvenance(x.Root, m, lk, p, e.Commit, run, len(old)+i+1, hostedRun)
		if err != nil {
			return err
		}
		pv.Repository = x.Cfg.CI.Repository
		if e.Op == OpExtend {
			prev, err := readProvenance(x.Repo.DataDir, e.Package, e.Version)
			if err != nil {
				return err
			}
			mergeProvenance(pv, prev, e, hostedRun)
		}
		if e.Provenance, err = WriteProvenance(x.Repo.DataDir, pv); err != nil {
			return err
		}
	}
	return nil
}

// readProvenance lee provenance.json de una versión en <data>; nil si no
// existe (versiones publicadas antes de la 009).
func readProvenance(data, pkg, version string) (*Provenance, error) {
	b, err := os.ReadFile(ProvenancePath(data, pkg, version))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pv Provenance
	if err := json.Unmarshal(b, &pv); err != nil {
		return nil, fmt.Errorf("%s: %v", ProvenancePath(data, pkg, version), err)
	}
	return &pv, nil
}

// mergeProvenance convierte pv (reunido desde dist/, con el run de la
// ampliación) en la procedencia de una versión ampliada (specs/010,
// data-model §8): las atestaciones, pruebas, .buildinfo y supply de las
// combinaciones ya publicadas se toman de prev sin cambios, con su run
// explícito; las nuevas llevan el run de la ampliación; run, run_url,
// manifest_commit, upstream y audit_seq siguen siendo los de la publicación
// original y extend_seqs suma esta entrada. Sin prev (versión publicada antes
// de la 009), las combinaciones viejas quedan sin run: su .deb se verifica sin
// atestación, como en el modo local.
func mergeProvenance(pv, prev *Provenance, e *Entry, run *supply.Run) {
	isNew := func(suite, arch string) bool {
		return slices.Contains(e.Arches, arch) || (suite != "" && slices.Contains(e.Suites, suite))
	}
	var prevRun *supply.Run
	if prev != nil {
		prevRun = prev.Run
	}
	oldAtt := map[string]ProvAttestation{}
	oldTest := map[string]ProvTest{}
	if prev != nil {
		for _, a := range prev.Attestations {
			oldAtt[a.Suite+"/"+a.Arch+"/"+a.Subject] = a
		}
		for _, t := range prev.Tests {
			oldTest[t.Suite+"/"+t.Arch] = t
		}
	}
	for i, a := range pv.Attestations {
		if isNew(a.Suite, a.Arch) {
			pv.Attestations[i].Run = run
			continue
		}
		if old, ok := oldAtt[a.Suite+"/"+a.Arch+"/"+a.Subject]; ok {
			a = old
		}
		if a.Run == nil {
			a.Run = prevRun
		}
		if prevRun == nil && a.Run == nil {
			a.RekorURL = ""
		}
		pv.Attestations[i] = a
	}
	for i, t := range pv.Tests {
		if isNew(t.Suite, t.Arch) {
			pv.Tests[i].Run = run
			continue
		}
		if old, ok := oldTest[t.Suite+"/"+t.Arch]; ok {
			t = old
		}
		if t.Run == nil {
			t.Run = prevRun
		}
		pv.Tests[i] = t
	}
	pv.Run = prevRun
	if prev == nil {
		pv.RunURL = ""
		return
	}
	pv.RunURL, pv.ManifestCommit, pv.Upstream = prev.RunURL, prev.ManifestCommit, prev.Upstream
	for _, b := range prev.Buildinfo {
		if !slices.Contains(pv.Buildinfo, b) {
			pv.Buildinfo = append(pv.Buildinfo, b)
		}
	}
	sort.Strings(pv.Buildinfo)
	if len(prev.Supply) > 0 {
		pv.Supply = prev.Supply
	}
	pv.ExtendSeqs = append(slices.Clone(prev.ExtendSeqs), pv.AuditSeq)
	pv.AuditSeq = prev.AuditSeq
}
