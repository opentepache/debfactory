package ci

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"debfactory/internal/ci/citest"
	"debfactory/internal/forge"
	"debfactory/internal/report"
	"debfactory/internal/testutil"
)

// artifactServer imita la API de artefactos y el almacén de otro dominio
// (localhost frente a 127.0.0.1) al que redirige.
type artifactServer struct {
	*httptest.Server
	mu        sync.Mutex
	arts      []forge.Artifact
	zips      map[int64][]byte
	calls     map[int64]int
	fail      func(id int64, call int, w http.ResponseWriter) bool // true = ya respondió
	total     int                                                  // total_count, si no es 0
	now, peak int
	leaked    bool // el almacén recibió el token
}

func newArtifactServer(t *testing.T) *artifactServer {
	s := &artifactServer{zips: map[int64][]byte{}, calls: map[int64]int{}}
	mux := http.NewServeMux()
	base := "/repos/" + citest.Repo + "/actions/"
	mux.HandleFunc("GET "+base+"runs/77/artifacts", func(w http.ResponseWriter, r *http.Request) {
		// Páginas de 2 para recorrer la paginación.
		n := 0
		fmt.Sscan(r.URL.Query().Get("page"), &n)
		end := min(2*n+2, len(s.arts))
		if end < len(s.arts) {
			w.Header().Set("Link", fmt.Sprintf(`<%s%sruns/77/artifacts?page=%d>; rel="next"`, s.URL, base, n+1))
		}
		total := len(s.arts)
		if s.total != 0 {
			total = s.total
		}
		json.NewEncoder(w).Encode(map[string]any{"total_count": total, "artifacts": s.arts[2*n : end]})
	})
	mux.HandleFunc("GET "+base+"artifacts/{id}/zip", func(w http.ResponseWriter, r *http.Request) {
		var id int64
		fmt.Sscan(r.PathValue("id"), &id)
		if r.Header.Get("Authorization") != "Bearer tok-secreto" || r.Header.Get("User-Agent") != "debfactory" {
			http.Error(w, `{"message":"sin token o User-Agent"}`, 401)
			return
		}
		s.mu.Lock()
		s.calls[id]++
		call := s.calls[id]
		s.mu.Unlock()
		if s.fail != nil && s.fail(id, call, w) {
			return
		}
		http.Redirect(w, r, fmt.Sprintf("%s/blob/%d?sig=firma-secreta", strings.Replace(s.URL, "127.0.0.1", "localhost", 1), id), 302)
	})
	mux.HandleFunc("GET /blob/{id}", func(w http.ResponseWriter, r *http.Request) {
		var id int64
		fmt.Sscan(r.PathValue("id"), &id)
		s.mu.Lock()
		s.leaked = s.leaked || r.Header.Get("Authorization") != ""
		s.now++
		s.peak = max(s.peak, s.now)
		s.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		s.mu.Lock()
		s.now--
		s.mu.Unlock()
		w.Write(s.zips[id])
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func (s *artifactServer) add(id int64, name string, entries ...testutil.Entry) {
	z := testutil.Zip(entries)
	sum := sha256.Sum256(z)
	s.zips[id] = z
	s.arts = append(s.arts, forge.Artifact{ID: id, Name: name, Size: int64(len(z)), Digest: "sha256:" + hex.EncodeToString(sum[:])})
}

// run ejecuta ci artifacts y devuelve el directorio, la salida, las esperas y
// el error.
func (s *artifactServer) run(t *testing.T) (string, string, []time.Duration, error) {
	t.Helper()
	cfg := testConfig(t)
	cfg.CI.Repository = citest.Repo
	var out bytes.Buffer
	var mu sync.Mutex
	var waits []time.Duration
	retry := forge.DefaultRetry(func(m string) {
		mu.Lock()
		defer mu.Unlock()
		out.WriteString(m + "\n")
	})
	retry.Sleep = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		defer mu.Unlock()
		waits = append(waits, d)
		return ctx.Err()
	}
	r := &Runner{Cfg: cfg, Out: &report.Printer{Out: &out, Err: &out}, Retry: &retry,
		Env: &Env{APIURL: s.URL, Token: "tok-secreto", Repository: citest.Repo, RunID: "77", RunnerTemp: t.TempDir()}}
	dir := filepath.Join(t.TempDir(), "artifacts")
	err := r.DownloadArtifacts(context.Background(), Options{Artifacts: dir})
	text := out.String()
	if err != nil {
		text += err.Error()
	}
	for _, secret := range []string{"tok-secreto", "firma-secreta"} {
		if strings.Contains(text, secret) {
			t.Errorf("la salida contiene %s: %s", secret, text)
		}
	}
	if s.leaked {
		t.Error("el token llegó al almacén de otro dominio")
	}
	// Ni zips ni directorios a medias.
	if left, _ := filepath.Glob(filepath.Join(dir, ".*-*")); len(left) != 0 {
		t.Errorf("restos: %v", left)
	}
	return dir, text, waits, err
}

func TestDownloadArtifacts(t *testing.T) {
	s := newArtifactServer(t)
	s.add(5, "build-x-trixie-amd64-0", testutil.Entry{Name: "viejo", Body: []byte("v")})
	for i := range 40 {
		s.add(int64(100+i), fmt.Sprintf("test-x-%d", i), testutil.Entry{Name: "test.json", Body: []byte(fmt.Sprint(i))})
	}
	// El job repetido volvió a subir el suyo: vale el más reciente.
	s.add(900, "build-x-trixie-amd64-0", testutil.Entry{Name: "sub/x_1~tepache1+deb13_amd64.deb", Body: []byte("deb")})
	// Cada artefacto falla la primera vez, como en una red que pierde conexiones.
	s.fail = func(_ int64, call int, w http.ResponseWriter) bool {
		if call > 1 {
			return false
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			conn.Close()
		}
		return true
	}
	dir, out, _, err := s.run(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for i := range 40 {
		if b, _ := os.ReadFile(filepath.Join(dir, fmt.Sprintf("test-x-%d", i), "test.json")); string(b) != fmt.Sprint(i) {
			t.Errorf("test-x-%d: %q", i, b)
		}
	}
	build := filepath.Join(dir, "build-x-trixie-amd64-0")
	if b, _ := os.ReadFile(filepath.Join(build, "sub", "x_1~tepache1+deb13_amd64.deb")); string(b) != "deb" {
		t.Errorf("artefacto repetido: %q", b)
	}
	if _, err := os.Stat(filepath.Join(build, "viejo")); err == nil || s.calls[5] != 0 {
		t.Error("se bajó el artefacto del intento anterior")
	}
	if s.peak > artifactWorkers {
		t.Errorf("%d descargas a la vez, máximo %d", s.peak, artifactWorkers)
	}
	if !strings.Contains(out, "41 artefactos") {
		t.Errorf("sin resumen: %s", out)
	}
}

func TestDownloadArtifactsEmpty(t *testing.T) {
	dir, _, _, err := newArtifactServer(t).run(t)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Errorf("una ejecución sin artefactos deja el directorio vacío: %v", err)
	}
}

func TestDownloadArtifactsErrors(t *testing.T) {
	ok := testutil.Entry{Name: "a", Body: []byte("a")}
	status := func(code int, h map[string]string) func(int64, int, http.ResponseWriter) bool {
		return func(_ int64, _ int, w http.ResponseWriter) bool {
			for k, v := range h {
				w.Header().Set(k, v)
			}
			http.Error(w, `{"message":"no"}`, code)
			return true
		}
	}
	for _, c := range []struct {
		name  string
		setup func(s *artifactServer)
		want  string
		calls int
	}{
		{"5xx persistente", func(s *artifactServer) { s.fail = status(502, nil) }, "tras 4 intentos", 4},
		{"sin permiso no se repite", func(s *artifactServer) { s.fail = status(403, nil) }, "HTTP 403", 1},
		{"caducado al bajar", func(s *artifactServer) { s.fail = status(410, nil) }, "HTTP 410", 1},
		{"límite que tarda demasiado", func(s *artifactServer) {
			s.fail = status(429, map[string]string{"Retry-After": "7200"})
		}, "límite de peticiones", 1},
		{"digest distinto", func(s *artifactServer) { s.arts[0].Digest = "sha256:00" }, "no es el que declara GitHub", 4},
		{"caducado", func(s *artifactServer) { s.arts[0].Expired = true }, "caducó", 0},
		{"nombre con ruta", func(s *artifactServer) { s.arts[0].Name = "../x" }, "no válido", 0},
		{"lista incompleta", func(s *artifactServer) { s.total = 9 }, "incompleta (1 de 9)", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newArtifactServer(t)
			s.add(1, "test-x", ok)
			c.setup(s)
			dir, out, _, err := s.run(t)
			if err == nil || !strings.Contains(out, c.want) {
				t.Errorf("se esperaba %q: %v\n%s", c.want, err, out)
			}
			if s.calls[1] != c.calls {
				t.Errorf("%d descargas, se esperaban %d", s.calls[1], c.calls)
			}
			if _, err := os.Stat(filepath.Join(dir, "test-x")); err == nil {
				t.Error("quedó un artefacto que no se aceptó")
			}
		})
	}
}

// El límite de peticiones se espera y no cuenta como intento fallido.
func TestDownloadArtifactsRateLimit(t *testing.T) {
	s := newArtifactServer(t)
	s.add(1, "test-x", testutil.Entry{Name: "a", Body: []byte("a")})
	s.fail = func(_ int64, call int, w http.ResponseWriter) bool {
		if call > 1 {
			return false
		}
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(time.Now().Add(30*time.Minute).Unix()))
		http.Error(w, `{"message":"API rate limit exceeded"}`, 403)
		return true
	}
	_, out, waits, err := s.run(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(waits) != 1 || waits[0] < 29*time.Minute || waits[0] > 31*time.Minute {
		t.Errorf("esperas: %v", waits)
	}
}

func TestUnzipArtifactRejects(t *testing.T) {
	for _, c := range []struct {
		name  string
		entry testutil.Entry
		want  string
	}{
		{"fuera", testutil.Entry{Name: "../fuera", Body: []byte("x")}, "ruta no permitida"},
		{"absoluta", testutil.Entry{Name: "/etc/x", Body: []byte("x")}, "ruta no permitida"},
		{"enlace", testutil.Entry{Name: "l", Link: "/etc/passwd"}, "no es un archivo normal"},
		{"enorme", testutil.Entry{Name: "g", Body: []byte(strings.Repeat("x", 100))}, "demasiado grande"},
	} {
		z := testutil.Zip([]testutil.Entry{c.entry})
		parent := t.TempDir()
		dir := filepath.Join(parent, "d")
		os.Mkdir(dir, 0o755)
		if err := unzipArtifact(bytes.NewReader(z), int64(len(z)), dir, 10); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if _, err := os.Stat(filepath.Join(parent, "fuera")); err == nil {
			t.Errorf("%s: escribió fuera", c.name)
		}
	}
}
