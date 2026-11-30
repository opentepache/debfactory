//go:build e2e

package repotest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"debfactory/internal/build"
	"debfactory/internal/config"
	"debfactory/internal/fetch"
	"debfactory/internal/installtest"
	"debfactory/internal/manifest"
	"debfactory/internal/report"
	"debfactory/internal/testutil"
)

// El proyecto de los E2E (specs/010, research D8): config/ y docs/ de
// testdata/project, el canario real bob y el paquete sintético tepache-tiny,
// cuyo release se compila y se sirve en local. Se compila una vez por
// ejecución de las pruebas (antes, `just e2e` compilaba testdata/project
// entero con `build --all`).
const (
	canary     = "bob"
	tinyName   = "tepache-tiny"
	tinyRepo   = "opentepache/tepache-tiny"
	tinyDate   = 1767225600 // 2026-01-01, fecha fija del release
	arm64Suite = "trixie"   // la única suite con arm64 en los E2E (FR-017)
)

var tinyFixture = filepath.Join(realRoot, "testdata", "fixtures", "tiny")

// shared es el proyecto compilado, común a todos los E2E del proceso.
var shared struct {
	once sync.Once
	dir  string
	err  error
	// transport manda github.com/opentepache/tepache-tiny y su API al
	// servidor local, y lo demás a la red (bob es un paquete real).
	transport http.RoundTripper
	srv       *httptest.Server
}

func TestMain(m *testing.M) {
	code := m.Run()
	if shared.srv != nil {
		shared.srv.Close()
	}
	if shared.dir != "" {
		os.RemoveAll(shared.dir)
	}
	os.Exit(code)
}

// e2eProject devuelve la raíz del proyecto compilado (config, docs,
// packages con lockfiles y dist con .deb, build.json y test.json).
func e2eProject(t *testing.T) string {
	t.Helper()
	shared.once.Do(func() { shared.dir, shared.err = buildProject() })
	if shared.err != nil {
		t.Fatalf("proyecto de los E2E: %v", shared.err)
	}
	return shared.dir
}

// e2eArches son las arquitecturas que los E2E prueban en una suite
// (specs/010, FR-017): amd64 en todas y arm64 solo en arm64Suite (o en la
// primera suite si arm64Suite no está configurada).
func e2eArches(cfg *config.Config, suite string) []string {
	armSuite := arm64Suite
	if _, ok := cfg.Suite(armSuite); !ok && len(cfg.Suites) > 0 {
		armSuite = cfg.Suites[0].Name
	}
	var out []string
	for _, a := range cfg.Arches {
		if a != "arm64" || suite == armSuite {
			out = append(out, a)
		}
	}
	return out
}

// tinyRoute es el transporte de los E2E.
type tinyRoute struct{ local http.RoundTripper }

func (r tinyRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	if (req.URL.Host == "github.com" && strings.HasPrefix(req.URL.Path, "/"+tinyRepo+"/")) ||
		(req.URL.Host == "api.github.com" && strings.HasPrefix(req.URL.Path, "/repos/"+tinyRepo+"/")) {
		return r.local.RoundTrip(req)
	}
	return http.DefaultTransport.RoundTrip(req)
}

// e2eFetch es un Fetcher y un cliente de GitHub con el transporte de los E2E.
func e2eFetch(cache string) (*fetch.Fetcher, *fetch.GitHub) {
	return fetch.New(cache, 10*time.Minute, shared.transport),
		&fetch.GitHub{Client: &http.Client{Transport: shared.transport}, Token: os.Getenv("GITHUB_TOKEN")}
}

func buildProject() (string, error) {
	ctx := context.Background()
	dir, err := os.MkdirTemp("", "debfactory-e2e-project-")
	if err != nil {
		return "", err
	}
	src := testutil.ProjectRoot()
	for _, d := range []string{"config", "docs"} {
		if err := copyTree(filepath.Join(src, d), filepath.Join(dir, d)); err != nil {
			return "", err
		}
	}
	if err := copyTree(filepath.Join(src, "packages", canary), filepath.Join(dir, "packages", canary)); err != nil {
		return "", err
	}
	man, err := os.ReadFile(filepath.Join(tinyFixture, tinyName+".yaml"))
	if err != nil {
		return "", err
	}
	os.MkdirAll(filepath.Join(dir, "packages", tinyName), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "packages", tinyName, tinyName+".yaml"), man, 0o644); err != nil {
		return "", err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return "", err
	}
	m, err := manifest.Validate(dir, cfg, tinyName)
	if err != nil {
		return "", err
	}
	files, err := tinyRelease(m.Version, cfg.Arches)
	if err != nil {
		return "", err
	}
	shared.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := files[r.Host+r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	shared.transport = tinyRoute{local: testutil.Redirect{Server: shared.srv}}
	var out bytes.Buffer
	w := captureWriter{&out}
	cache := filepath.Join(os.TempDir(), "debfactory-e2e-cache")
	fe, gh := e2eFetch(cache)
	e := &build.Env{Root: dir, Workdir: filepath.Join(dir, ".work"), Cfg: cfg, Fetcher: fe, GitHub: gh,
		Out: &report.Printer{Out: w, Err: w}}
	e.Defaults()
	if err := e.Lock(ctx, tinyName, false); err != nil {
		return "", fmt.Errorf("lock %s: %v\n%s", tinyName, err, out.String())
	}
	for _, name := range []string{canary, tinyName} {
		if err := e.Build(ctx, name, build.Options{}); err != nil {
			return "", canaryErr(name, fmt.Errorf("build %s: %v\n%s", name, err, out.String()))
		}
		if err := fixtureReports(dir, cfg, name); err != nil {
			return "", err
		}
	}
	os.RemoveAll(filepath.Join(dir, ".work"))
	return dir, nil
}

// canaryErr distingue un fallo del canario real (upstream no disponible o
// cambiado) de un fallo de la herramienta (specs/010, T046).
func canaryErr(name string, err error) error {
	if err == nil || name != canary {
		return err
	}
	return fmt.Errorf("canario (%s): %w", canary, err)
}

// fixtureReports escribe el test.json de cada arquitectura de name con las
// suites no excluidas aprobadas, para que repo.Inputs deje publicar: la
// instalación real la prueban los E2E (TestE2ERepo instala en cada suite con
// apt, como un usuario) y la prueba de instalación de la herramienta,
// TestE2ELevel2 y las pruebas de installtest. Antes la daba `just check`
// con `test --all` sobre los paquetes reales (FR-016).
func fixtureReports(dir string, cfg *config.Config, name string) error {
	m, err := manifest.Validate(dir, cfg, name)
	if err != nil {
		return err
	}
	for _, arch := range m.Arches(cfg.Arches) {
		base := filepath.Join(dir, "dist", m.DebBase(arch))
		sha, err := fetch.SHA256File(base + ".deb")
		if err != nil {
			return err
		}
		rep := installtest.Report{Package: name, Version: m.DebVersion(), Arch: arch, DebSHA256: sha, Versions: "pass", Overall: "pass"}
		for _, s := range cfg.Suites {
			if reason, ex := m.Exclude.Suites[s.Name]; ex {
				rep.Results = append(rep.Results, installtest.Result{Suite: s.Name, Status: "excluded", Reason: reason})
				continue
			}
			rep.Results = append(rep.Results, installtest.Result{Suite: s.Name, Status: "pass", Reason: "fixture de los E2E"})
		}
		b, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(base+".test.json", b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// tinyRelease compila tepache-tiny para cada arquitectura (estático,
// -trimpath, sin build id) y arma un release determinista: un tar.gz por
// arquitectura con el binario y LICENSE, y SHA256SUMS. Devuelve host+ruta →
// contenido, más la respuesta de la API de releases.
func tinyRelease(version string, arches []string) (map[string][]byte, error) {
	files := map[string][]byte{}
	tag := "v" + version
	dl := "github.com/" + tinyRepo + "/releases/download/" + tag + "/"
	var sums strings.Builder
	var assets []map[string]string
	work, err := os.MkdirTemp("", "tepache-tiny-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	for _, arch := range arches {
		bin := filepath.Join(work, "tepache-tiny-"+arch)
		cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -buildid= -X main.version="+version, "-o", bin, ".")
		cmd.Dir = tinyFixture
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+arch, "GOTOOLCHAIN=local", "GOFLAGS=")
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("go build tepache-tiny %s: %v\n%s", arch, err, out)
		}
		data, err := os.ReadFile(bin)
		if err != nil {
			return nil, err
		}
		tgz, err := tarGz(map[string]tarFile{"tepache-tiny": {data, 0o755}, "LICENSE": {[]byte(testutil.MITText), 0o644}})
		if err != nil {
			return nil, err
		}
		name := fmt.Sprintf("tepache-tiny_%s_linux_%s.tar.gz", version, arch)
		files[dl+name] = tgz
		fmt.Fprintf(&sums, "%s  %s\n", fetch.SHA256(tgz), name)
		assets = append(assets, map[string]string{"name": name})
	}
	files[dl+"SHA256SUMS"] = []byte(sums.String())
	assets = append(assets, map[string]string{"name": "SHA256SUMS"})
	rel, _ := json.Marshal(map[string]any{"tag_name": tag, "published_at": time.Unix(tinyDate, 0).UTC().Format(time.RFC3339),
		"assets": assets, "prerelease": false, "draft": false})
	files["api.github.com/repos/"+tinyRepo+"/releases/tags/"+tag] = rel
	return files, nil
}

type tarFile struct {
	data []byte
	mode int64
}

// tarGz arma un tar.gz determinista (orden fijo, fecha y dueño fijos).
func tarGz(entries map[string]tarFile) ([]byte, error) {
	var buf bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	gz.ModTime = time.Unix(tinyDate, 0)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"LICENSE", "tepache-tiny"} {
		f, ok := entries[name]
		if !ok {
			continue
		}
		hdr := &tar.Header{Name: name, Mode: f.mode, Size: int64(len(f.data)), ModTime: time.Unix(tinyDate, 0),
			Uname: "root", Gname: "root", Format: tar.FormatPAX}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// copyTree copia un árbol de archivos.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// TestE2ETiny (specs/010, T044): el release sintético es determinista y el
// proyecto de los E2E se compila con el canario y tepache-tiny.
func TestE2ETiny(t *testing.T) {
	a, err := tinyRelease("1.0.0", []string{"amd64"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := tinyRelease("1.0.0", []string{"amd64"})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range a {
		if !bytes.Equal(v, b[k]) {
			t.Errorf("%s no es determinista", k)
		}
	}
	dir := e2eProject(t)
	for _, name := range []string{canary, tinyName} {
		if m, _ := filepath.Glob(filepath.Join(dir, "dist", name+"_*.deb")); len(m) == 0 {
			t.Errorf("no se compiló %s", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "packages", tinyName, tinyName+".lock.yaml")); err != nil {
		t.Errorf("no se generó el lockfile de %s: %v", tinyName, err)
	}
}
