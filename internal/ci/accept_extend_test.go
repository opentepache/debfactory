package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/build"
	"debfactory/internal/config"
	"debfactory/internal/fetch"
	"debfactory/internal/installtest"
	"debfactory/internal/manifest"
	"debfactory/internal/repo"
	"debfactory/internal/supply"
	"debfactory/internal/testutil"
)

// extendFixture es un acceptFixture con una versión ya publicada: estado en
// el checkout, almacén y procedencia anterior en <data>.
type extendFixture struct {
	*acceptFixture
	data  string
	store repo.Store
}

func newExtendFixture(t *testing.T) *extendFixture {
	f := &extendFixture{acceptFixture: newAcceptFixture(t), data: t.TempDir()}
	f.store = repo.StoreFor(f.data)
	f.r.Repo = &repo.Env{DataDir: f.data, Cfg: f.cfg}
	return f
}

func (f *extendFixture) put(name string, data []byte) string {
	f.t.Helper()
	tmp := filepath.Join(f.t.TempDir(), name)
	os.WriteFile(tmp, data, 0o644)
	sha := fetch.SHA256(data)
	if err := f.store.PutFor(tmp, name, sha); err != nil {
		f.t.Fatal(err)
	}
	return sha
}

func (f *extendFixture) publish(pkg string, p repo.Published) {
	f.t.Helper()
	st := repo.Empty()
	st.Packages[pkg] = []repo.Published{p}
	if err := st.Write(f.root); err != nil {
		f.t.Fatal(err)
	}
}

func (f *extendFixture) prevProvenance(pv *Provenance) {
	f.t.Helper()
	if _, err := WriteProvenance(f.data, pv); err != nil {
		f.t.Fatal(err)
	}
}

func suiteNames(ss []config.Suite) []string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Name)
	}
	return out
}

// TestAcceptExtendLevel1 (specs/010, T006): una ampliación de nivel 1 a una
// suite nueva acepta solo los informes de esa suite, repone los resultados de
// las publicadas, reconstruye el .deb publicado en la PC y deja un test.json
// por arquitectura que pasa repo.Inputs; una ampliación solo a arm64 hace la
// prueba de humo con el .deb amd64 publicado; un .deb del almacén alterado o
// una prueba fallida en una de dos suites nuevas no se aceptan.
func TestAcceptExtendLevel1(t *testing.T) {
	ctx := context.Background()
	f := newExtendFixture(t)
	ok := filepath.Join(testutil.RepoRoot(), "testdata", "fixtures", "ok")
	for _, n := range []string{"example.yaml", "example.lock.yaml"} {
		b, _ := os.ReadFile(filepath.Join(ok, n))
		os.WriteFile(filepath.Join(f.root, "packages", n), b, 0o644)
	}
	m, err := manifest.Validate(f.root, f.cfg, "example")
	if err != nil {
		t.Fatal(err)
	}
	// La versión publicada: el mismo build de la PC, guardado en el almacén.
	debs := map[string][]byte{}
	debSHA := map[string]string{}
	for _, arch := range f.cfg.Arches {
		b := f.r.Build()
		b.Dist = filepath.Join(t.TempDir(), "dist")
		if err := b.Build(ctx, "example", build.Options{Arch: arch}); err != nil {
			t.Fatal(err)
		}
		debs[arch], _ = os.ReadFile(filepath.Join(b.Dist, m.DebBase(arch)+".deb"))
		debSHA[arch] = f.put(m.DebBase(arch)+".deb", debs[arch])
	}
	all := suiteNames(f.cfg.Suites)
	n := len(all)
	oldRun := supply.Run{Repo: testRun.Repo, Workflow: testRun.Workflow, Ref: testRun.Ref, Commit: "0ld"}
	prevTests := func(suites, arches []string) []ProvTest {
		var out []ProvTest
		for _, s := range suites {
			for _, a := range arches {
				out = append(out, ProvTest{Suite: s, Arch: a, Status: "pass"})
			}
		}
		return out
	}
	reset := func() {
		os.RemoveAll(filepath.Join(f.root, "dist"))
		os.RemoveAll(f.art)
		os.MkdirAll(f.art, 0o755)
		f.smoked, f.rejected = nil, map[string]bool{}
	}

	// 1. Suite nueva: todas publicadas menos la última.
	reset()
	f.publish("example", repo.Published{Version: m.DebVersion(), Suites: all[:n-1], Debs: debSHA})
	f.prevProvenance(&Provenance{Package: "example", Version: m.DebVersion(), Level: 1, Run: &oldRun,
		Tests: prevTests(all[:n-1], f.cfg.Arches)})
	for _, arch := range f.cfg.Arches {
		f.testJSON("example", all[n-1], arch, debSHA[arch])
	}
	ext := &AffectedPackage{Package: "example", Version: m.DebVersion(), Reason: Extend, Suites: all[n-1:]}
	if _, err := f.r.AcceptPackage(ctx, f.root, "example", f.accept(), ext); err != nil {
		t.Fatalf("suite nueva: %v", err)
	}
	var merged installtest.Report
	b, _ := os.ReadFile(filepath.Join(f.root, "dist", m.DebBase("arm64")+".test.json"))
	json.Unmarshal(b, &merged)
	restored := 0
	for _, r := range merged.Results {
		if r.Restored {
			restored++
		}
		if r.Suite == all[n-1] && r.Restored {
			t.Errorf("la suite nueva no se repone: %+v", r)
		}
	}
	if len(merged.Results) != n || restored != n-1 || merged.DebSHA256 != debSHA["arm64"] {
		t.Errorf("test.json unido = %s", b)
	}
	if _, err := repo.Inputs(f.root, f.cfg, "example", m.DebVersion()); err != nil {
		t.Errorf("inputs de publicación: %v", err)
	}
	if strings.Join(f.smoked, ",") != all[0]+"/amd64" {
		t.Errorf("prueba de humo = %v", f.smoked)
	}

	// 2. Dos suites nuevas y una prueba fallida: no se acepta ninguna (FR-003a).
	reset()
	f.publish("example", repo.Published{Version: m.DebVersion(), Suites: all[:n-2], Debs: debSHA})
	f.prevProvenance(&Provenance{Package: "example", Version: m.DebVersion(), Level: 1, Run: &oldRun,
		Tests: prevTests(all[:n-2], f.cfg.Arches)})
	for _, s := range all[n-2:] {
		for _, arch := range f.cfg.Arches {
			f.testJSON("example", s, arch, debSHA[arch])
		}
	}
	bad := installtest.Report{Package: "example", Arch: "amd64", DebSHA256: debSHA["amd64"], Versions: "pass", Overall: "fail",
		Results: []installtest.Result{{Suite: all[n-1], Status: "fail", Stage: "run"}}}
	bb, _ := json.Marshal(bad)
	f.write(filepath.Join(testArtifact("example", all[n-1], "amd64"), "test.json"), bb)
	ext = &AffectedPackage{Package: "example", Version: m.DebVersion(), Reason: Extend, Suites: all[n-2:]}
	if _, err := f.r.AcceptPackage(ctx, f.root, "example", f.accept(), ext); err == nil || !strings.Contains(err.Error(), ": test:") {
		t.Errorf("una de dos suites falla: %v", err)
	}

	// 3. Solo arm64: el amd64 publicado sale del almacén y hace la prueba de
	// humo; arm64 se compila en GitHub y se prueba en todas las suites.
	reset()
	f.publish("example", repo.Published{Version: m.DebVersion(), Suites: all, Arches: []string{"amd64"},
		Debs: map[string]string{"amd64": debSHA["amd64"]}})
	f.prevProvenance(&Provenance{Package: "example", Version: m.DebVersion(), Level: 1, Run: &oldRun,
		Tests: prevTests(all, []string{"amd64"})})
	f.write(filepath.Join(l1Artifact("example", "arm64"), m.DebBase("arm64")+".deb"), debs["arm64"])
	for _, s := range all {
		f.testJSON("example", s, "arm64", debSHA["arm64"])
	}
	ext = &AffectedPackage{Package: "example", Version: m.DebVersion(), Reason: Extend, Arches: []string{"arm64"}}
	if _, err := f.r.AcceptPackage(ctx, f.root, "example", f.accept(), ext); err != nil {
		t.Fatalf("solo arm64: %v", err)
	}
	if strings.Join(f.smoked, ",") != all[0]+"/amd64" {
		t.Errorf("prueba de humo con el amd64 publicado = %v", f.smoked)
	}
	if _, err := repo.Inputs(f.root, f.cfg, "example", m.DebVersion()); err != nil {
		t.Errorf("inputs de publicación: %v", err)
	}

	// 4. El .deb amd64 del almacén está alterado: falla y no hay humo.
	reset()
	os.WriteFile(f.store.Path(debSHA["amd64"]), []byte("alterado"), 0o644)
	f.write(filepath.Join(l1Artifact("example", "arm64"), m.DebBase("arm64")+".deb"), debs["arm64"])
	for _, s := range all {
		f.testJSON("example", s, "arm64", debSHA["arm64"])
	}
	if _, err := f.r.AcceptPackage(ctx, f.root, "example", f.accept(), ext); err == nil || !strings.Contains(err.Error(), ": verify:") {
		t.Errorf("almacén alterado: %v", err)
	}
	if len(f.smoked) != 0 {
		t.Errorf("se probó un .deb alterado: %v", f.smoked)
	}
}

// level2Data son los archivos simulados de tepache-hello en una suite.
func level2Data(m *manifest.Manifest, s config.Suite, arch string) (dsc, tar, deb, bi []byte) {
	v := m.SuiteVersion(s.Level2Suffix)
	return []byte("dsc " + v), []byte("debian " + v), []byte("deb " + v + " " + arch), []byte("bi")
}

// TestAcceptExtendLevel2 (specs/010, T006): una ampliación de nivel 2 acepta
// las combinaciones nuevas, repone las publicadas del almacén con build.json y
// test.json restored, y pasa repo.Inputs; un .orig o un .dsc regenerado
// distinto del publicado, o un archivo del almacén alterado, fallan.
func TestAcceptExtendLevel2(t *testing.T) {
	ctx := context.Background()
	f := newExtendFixture(t)
	l2 := filepath.Join(testutil.RepoRoot(), "testdata", "fixtures", "level2")
	for _, n := range []string{"tepache-hello.yaml", "tepache-hello.lock.yaml", "tepache-hello"} {
		if out, err := exec.Command("cp", "-a", filepath.Join(l2, n), filepath.Join(f.root, "packages")).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	m, err := manifest.Validate(f.root, f.cfg, "tepache-hello")
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := os.ReadFile(filepath.Join(l2, "tepache-hello-1.0.0.tar.gz"))
	suites := build.Level2Suites(f.cfg, m)
	oldRun := supply.Run{Repo: testRun.Repo, Workflow: testRun.Workflow, Ref: testRun.Ref, Commit: "0ld"}

	// published guarda en el almacén las suites y arquitecturas dadas y
	// devuelve la versión publicada y su procedencia.
	published := func(ss []config.Suite, arches []string) {
		p := repo.Published{Version: m.DebVersion(), Level: 2, Builds: map[string]repo.Build{},
			Orig: &repo.Orig{File: m.OrigName(), SHA256: f.put(m.OrigName(), orig)}}
		if !slices.Equal(arches, f.cfg.Arches) {
			p.Arches = arches
		}
		pv := &Provenance{Package: m.Name, Version: m.DebVersion(), Level: 2, Run: &oldRun}
		for _, s := range ss {
			v := m.SuiteVersion(s.Level2Suffix)
			dsc, tar, _, _ := level2Data(m, s, "")
			b := repo.Build{Version: v, DSC: f.put(repo.DscFile(m.Name, v), dsc), DebianTar: f.put(repo.DebianTarFile(m.Name, v), tar),
				Debs: map[string]string{}, Buildinfo: map[string]string{}}
			for _, a := range arches {
				_, _, deb, bi := level2Data(m, s, a)
				b.Debs[a] = f.put(repo.DebFile(m.Name, v, a), deb)
				b.Buildinfo[a] = f.put(repo.BuildinfoFile(m.Name, v, a), bi)
				pv.Tests = append(pv.Tests, ProvTest{Suite: s.Name, Arch: a, Status: "pass"})
			}
			p.Builds[s.Name] = b
			p.Suites = append(p.Suites, s.Name)
		}
		f.publish(m.Name, p)
		f.prevProvenance(pv)
	}
	// artifacts escribe lo que dejaría GitHub para esas suites (fuente) y
	// combinaciones (compilación y prueba).
	artifacts := func(src []config.Suite, combos map[string][]string) {
		sr := build.SourceResult{Package: m.Name, Version: m.Version, Suites: map[string]build.SourceSuite{}}
		for _, s := range src {
			v := m.SuiteVersion(s.Level2Suffix)
			dir := filepath.Join(sourceArtifact(m.Name), s.Name)
			dsc, tar, _, _ := level2Data(m, s, "")
			f.write(filepath.Join(dir, m.Name+"_"+v+".dsc"), dsc)
			f.write(filepath.Join(dir, m.Name+"_"+v+".debian.tar.xz"), tar)
			f.write(filepath.Join(dir, m.OrigName()), orig)
			sr.Suites[s.Name] = build.SourceSuite{DSC: m.Name + "_" + v + ".dsc", DSCSHA256: fetch.SHA256(dsc)}
			for _, arch := range combos[s.Name] {
				_, _, deb, bi := level2Data(m, s, arch)
				for vi := range 2 {
					art := buildArtifact(m.Name, s.Name, arch, vi)
					hb := build.HostedBuild{Package: m.Name, Version: v, Suite: s.Name, Arch: arch, Variant: vi,
						Deb: fmt.Sprintf("%s_%s_%s.deb", m.Name, v, arch), Buildinfo: fmt.Sprintf("%s_%s_%s.buildinfo", m.Name, v, arch),
						SHA256: fetch.SHA256(deb), BuildinfoSHA256: fetch.SHA256(bi), DSCSHA256: fetch.SHA256(dsc), Lintian: &build.HostedLint{Result: "pass"}}
					f.write(filepath.Join(art, hb.Deb), deb)
					f.write(filepath.Join(art, hb.Buildinfo), bi)
					b, _ := json.Marshal(hb)
					f.write(filepath.Join(art, "build.json"), b)
				}
				f.testJSON(m.Name, s.Name, arch, fetch.SHA256(deb))
			}
		}
		b, _ := json.Marshal(sr)
		f.write(filepath.Join(sourceArtifact(m.Name), "source.json"), b)
		f.write(filepath.Join(sourceArtifact(m.Name), "supply.json"), []byte(`{"package":"tepache-hello"}`))
	}
	reset := func() {
		os.RemoveAll(filepath.Join(f.root, "dist"))
		os.RemoveAll(f.art)
		os.MkdirAll(f.art, 0o755)
		f.smoked, f.rejected = nil, map[string]bool{}
		os.RemoveAll(f.data)
	}
	last := suites[len(suites)-1]
	both := []string{"amd64", "arm64"}

	// 1. Suite nueva.
	reset()
	published(suites[:len(suites)-1], both)
	artifacts([]config.Suite{last}, map[string][]string{last.Name: both})
	ext := &AffectedPackage{Package: m.Name, Version: m.DebVersion(), Reason: Extend, Suites: []string{last.Name}}
	if _, err := f.r.AcceptPackage(ctx, f.root, m.Name, f.accept(), ext); err != nil {
		t.Fatalf("suite nueva: %v", err)
	}
	if _, err := repo.Inputs(f.root, f.cfg, m.Name, m.DebVersion()); err != nil {
		t.Errorf("inputs de publicación: %v", err)
	}
	var bi struct {
		Restored bool `json:"restored"`
	}
	b, _ := os.ReadFile(filepath.Join(f.root, "dist", build.Level2Base(m, suites[0], "amd64")+".build.json"))
	if json.Unmarshal(b, &bi) != nil || !bi.Restored {
		t.Errorf("build.json repuesto = %s", b)
	}
	b, _ = os.ReadFile(filepath.Join(f.root, "dist", build.Level2Base(m, last, "amd64")+".build.json"))
	bi.Restored = false
	if json.Unmarshal(b, &bi) != nil || bi.Restored {
		t.Errorf("build.json nuevo = %s", b)
	}
	if strings.Join(f.smoked, ",") != suites[0].Name+"/amd64" {
		t.Errorf("prueba de humo = %v", f.smoked)
	}

	// 2. Solo arm64: las suites publicadas se recompilan (su .dsc debe ser
	// el publicado) y la prueba de humo usa el amd64 publicado.
	reset()
	published(suites, []string{"amd64"})
	combos := map[string][]string{}
	for _, s := range suites {
		combos[s.Name] = []string{"arm64"}
	}
	artifacts(suites, combos)
	ext = &AffectedPackage{Package: m.Name, Version: m.DebVersion(), Reason: Extend, Arches: []string{"arm64"}}
	if _, err := f.r.AcceptPackage(ctx, f.root, m.Name, f.accept(), ext); err != nil {
		t.Fatalf("solo arm64: %v", err)
	}
	if _, err := repo.Inputs(f.root, f.cfg, m.Name, m.DebVersion()); err != nil {
		t.Errorf("inputs de publicación: %v", err)
	}
	if len(f.smoked) != 1 || f.smoked[0] != suites[0].Name+"/amd64" {
		t.Errorf("prueba de humo con el amd64 publicado = %v", f.smoked)
	}

	cases := []struct {
		name  string
		setup func()
		stage string
	}{
		{"dsc regenerado distinto del publicado", func() {
			v := m.SuiteVersion(suites[0].Level2Suffix)
			dir := filepath.Join(sourceArtifact(m.Name), suites[0].Name)
			f.write(filepath.Join(dir, m.Name+"_"+v+".dsc"), []byte("otro dsc"))
			var sr build.SourceResult
			b, _ := os.ReadFile(filepath.Join(f.art, sourceArtifact(m.Name), "source.json"))
			json.Unmarshal(b, &sr)
			ss := sr.Suites[suites[0].Name]
			ss.DSCSHA256 = fetch.SHA256([]byte("otro dsc"))
			sr.Suites[suites[0].Name] = ss
			b, _ = json.Marshal(sr)
			f.write(filepath.Join(sourceArtifact(m.Name), "source.json"), b)
		}, "verify"},
		{"amd64 del almacén alterado", func() {
			st, _ := repo.ReadState(f.root)
			p, _ := st.Find(m.Name, m.DebVersion())
			os.WriteFile(f.store.Path(p.Builds[suites[0].Name].Debs["amd64"]), []byte("alterado"), 0o644)
		}, "verify"},
	}
	for _, c := range cases {
		reset()
		published(suites, []string{"amd64"})
		artifacts(suites, combos)
		c.setup()
		_, err := f.r.AcceptPackage(ctx, f.root, m.Name, f.accept(), ext)
		if err == nil || !strings.Contains(err.Error(), ": "+c.stage+":") {
			t.Errorf("%s: %v (se esperaba %s)", c.name, err, c.stage)
		}
	}

	// 3. Un .orig regenerado distinto del publicado (suite nueva).
	reset()
	published(suites[:len(suites)-1], both)
	artifacts([]config.Suite{last}, map[string][]string{last.Name: both})
	st, _ := repo.ReadState(f.root)
	p, _ := st.Find(m.Name, m.DebVersion())
	p.Orig.SHA256 = strings.Repeat("0", 64)
	st.Packages[m.Name] = []repo.Published{p}
	st.Write(f.root)
	ext = &AffectedPackage{Package: m.Name, Version: m.DebVersion(), Reason: Extend, Suites: []string{last.Name}}
	if _, err := f.r.AcceptPackage(ctx, f.root, m.Name, f.accept(), ext); err == nil || !strings.Contains(err.Error(), ": verify:") ||
		!strings.Contains(err.Error(), m.OrigName()) {
		t.Errorf("orig distinto del publicado: %v", err)
	}
}
