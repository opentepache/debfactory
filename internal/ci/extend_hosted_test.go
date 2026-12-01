//go:build integration

package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/build"
	"debfactory/internal/ci/citest"
	"debfactory/internal/config"
	"debfactory/internal/fetch"
	"debfactory/internal/installtest"
	"debfactory/internal/lint"
	"debfactory/internal/manifest"
	"debfactory/internal/supply"
)

// TestCIExtendHosted (specs/010, T007): en modo hospedado, ampliar una
// versión de nivel 2 a una suite nueva acepta solo los artefactos de GitHub
// de esa suite, no compila nada en la PC, publica con una entrada extend que
// solo lleva la suite nueva, deja la procedencia de las suites viejas igual y
// agrega la nueva con el run de la ampliación. Si una combinación nueva
// falla, no se publica nada y la ejecución siguiente la reintenta completa.
func TestCIExtendHosted(t *testing.T) {
	f := newMainFixtureWith(t, func(files map[string]string) { citest.InstallLevel2(t, files) })
	if err := f.main(); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	const pkg, ver = "tepache-hello", "1.0.0-0~tepache1"
	before, _ := f.state().Find(pkg, ver)
	prevProv, err := os.ReadFile(ProvenancePath(f.data, pkg, ver))
	if err != nil {
		t.Fatal(err)
	}
	f.mergeStatePR()

	// Un PR deja de excluir resolute.
	f.checkout()
	man := f.g.ReadFile("packages/tepache-hello.yaml")
	f.g.Write("packages/tepache-hello.yaml", strings.Replace(man, "    resolute: acotar la prueba de nivel 2 (tasks T003)\n", "", 1))
	f.g.Commit("tepache-hello en resolute")
	f.g.Git("push", "-q", "origin", "HEAD:main")

	run := supply.Run{Repo: citest.Repo, Workflow: ".github/workflows/main.yml", Ref: "refs/heads/main", Commit: "c0ffee"}
	hosted := func(failArm64 bool) error {
		f.all.Write(f.out.Bytes())
		f.out.Reset()
		f.built = nil
		sha := f.checkout()
		r := f.runner(sha)
		m, err := manifest.Validate(f.g.Work, f.cfg, pkg)
		if err != nil {
			t.Fatal(err)
		}
		art := t.TempDir()
		hostedArtifacts(t, art, f.g.Work, f.cfg, m, "resolute", failArm64)
		r.accept = &Accept{Dir: art, Run: run,
			Attest: func(context.Context, supply.Run, string, string) error { return nil },
			Smoke: func(_ context.Context, s config.Suite, d installtest.Deb) installtest.Result {
				return installtest.Result{Suite: s.Name, Status: "pass"}
			}}
		r.Build = func() *build.Env {
			return &build.Env{Cfg: f.cfg, Lint: func(context.Context, *config.Config, string) (*lint.Result, error) { return &lint.Result{}, nil }}
		}
		return r.Dispatch(context.Background(), "main", Options{Jobs: 4})
	}

	// 1. La prueba de arm64 en resolute falla: no se publica nada.
	if err := hosted(true); err == nil {
		t.Fatalf("se esperaba el fallo de resolute/arm64\n%s", f.out.String())
	}
	if p, _ := f.state().Find(pkg, ver); slices.Contains(p.Suites, "resolute") {
		t.Fatalf("se publicó una ampliación incompleta: %+v", p)
	}

	// 2. La ejecución siguiente la reintenta completa y publica.
	if err := hosted(false); err != nil {
		t.Fatalf("%v\n%s", err, f.out.String())
	}
	if slices.Contains(f.built, pkg) {
		t.Errorf("la PC compiló el nivel 2: %v", f.built)
	}
	after, _ := f.state().Find(pkg, ver)
	if !slices.Equal(after.Suites, []string{"bookworm", "trixie", "noble", "resolute"}) {
		t.Fatalf("ampliación: %+v\n%s", after, f.out.String())
	}
	for _, su := range before.Suites {
		if !after.Builds[su].Equal(before.Builds[su]) {
			t.Errorf("%s cambió al ampliar", su)
		}
	}
	audit := f.g.RemoteFile("debfactory/state", AuditFile)
	if !strings.Contains(audit, `"op":"extend","package":"tepache-hello","version":"1.0.0-0~tepache1","suites":["resolute"]`) {
		t.Errorf("auditoría de la ampliación:\n%s", audit)
	}
	var old, pv Provenance
	b, _ := os.ReadFile(ProvenancePath(f.data, pkg, ver))
	if json.Unmarshal(prevProv, &old) != nil || json.Unmarshal(b, &pv) != nil {
		t.Fatalf("procedencia: %s", b)
	}
	if pv.AuditSeq != old.AuditSeq || len(pv.ExtendSeqs) != 1 {
		t.Errorf("audit_seq %d → %d, extend_seqs %v", old.AuditSeq, pv.AuditSeq, pv.ExtendSeqs)
	}
	for _, a := range pv.Attestations {
		if a.Suite == "resolute" {
			if a.Run == nil || *a.Run != run {
				t.Errorf("la atestación nueva no lleva el run de la ampliación: %+v", a)
			}
			continue
		}
		i := slices.IndexFunc(old.Attestations, func(o ProvAttestation) bool { return o.Subject == a.Subject })
		if i < 0 || old.Attestations[i].Digest != a.Digest || a.Run != nil {
			t.Errorf("la atestación de %s cambió: %+v", a.Subject, a)
		}
	}
	for _, tt := range pv.Tests {
		if (tt.Suite == "resolute") != (tt.Run != nil) {
			t.Errorf("prueba %+v", tt)
		}
	}
}

// hostedArtifacts escribe en art lo que dejaría GitHub para ampliar m a
// suite: el fuente de esa suite y, por arquitectura, las dos variantes y su
// prueba (fallida en arm64 si failArm64). Los archivos son los reales de
// citest.FakeDistLevel2 (aptly los lee al publicar).
func hostedArtifacts(t *testing.T, art, root string, cfg *config.Config, m *manifest.Manifest, suite string, failArm64 bool) {
	t.Helper()
	citest.FakeDistLevel2(t, root, cfg, m)
	dist := filepath.Join(root, "dist")
	defer os.RemoveAll(dist)
	copyArt := func(rel, name string) []byte {
		data, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(art, rel, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return data
	}
	write := func(rel string, data []byte) {
		p := filepath.Join(art, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	i := slices.IndexFunc(cfg.Suites, func(s config.Suite) bool { return s.Name == suite })
	s := cfg.Suites[i]
	v := m.SuiteVersion(s.Level2Suffix)
	dir := filepath.Join(sourceArtifact(m.Name), suite)
	dsc := copyArt(dir, m.Name+"_"+v+".dsc")
	copyArt(dir, m.Name+"_"+v+".debian.tar.xz")
	copyArt(dir, m.OrigName())
	sr := build.SourceResult{Package: m.Name, Version: m.Version, Suites: map[string]build.SourceSuite{
		suite: {DSC: m.Name + "_" + v + ".dsc", DSCSHA256: fetch.SHA256(dsc)}}}
	b, _ := json.Marshal(sr)
	write(filepath.Join(sourceArtifact(m.Name), "source.json"), b)
	write(filepath.Join(sourceArtifact(m.Name), "supply.json"), []byte(`{"package":"tepache-hello"}`))
	for _, arch := range m.Arches(cfg.Arches) {
		base := fmt.Sprintf("%s_%s_%s", m.Name, v, arch)
		var deb, bi []byte
		for vi := range 2 {
			a := buildArtifact(m.Name, suite, arch, vi)
			deb, bi = copyArt(a, base+".deb"), copyArt(a, base+".buildinfo")
			hb := build.HostedBuild{Package: m.Name, Version: v, Suite: suite, Arch: arch, Variant: vi,
				Deb: base + ".deb", Buildinfo: base + ".buildinfo",
				SHA256: fetch.SHA256(deb), BuildinfoSHA256: fetch.SHA256(bi), DSCSHA256: fetch.SHA256(dsc), Lintian: &build.HostedLint{Result: "pass"}}
			b, _ := json.Marshal(hb)
			write(filepath.Join(a, "build.json"), b)
		}
		status := "pass"
		if failArm64 && arch == "arm64" {
			status = "fail"
		}
		rep := installtest.Report{Package: m.Name, Version: v, Arch: arch, DebSHA256: fetch.SHA256(deb), Versions: "pass", Overall: status,
			Results: []installtest.Result{{Suite: suite, Status: status}}}
		b, _ := json.Marshal(rep)
		write(filepath.Join(testArtifact(m.Name, suite, arch), "test.json"), b)
	}
}
