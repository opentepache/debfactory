package supply

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/lock"
)

const gomodFx = "../../testdata/gomod"

// fakeGo simula go mod vendor: copia el vendor/ del fixture a out (o el que
// se le dé) y puede tocar go.sum, como haría go si le faltara una línea.
type fakeGo struct {
	vendor    string // directorio con el vendor/ a copiar
	touchSum  bool
	err       error
	gotSource string
}

func (f *fakeGo) Vendor(ctx context.Context, src, out string) error {
	f.gotSource = src
	if f.err != nil {
		return f.err
	}
	if f.touchSum {
		fh, _ := os.OpenFile(filepath.Join(src, "go.sum"), os.O_APPEND|os.O_WRONLY, 0)
		fh.WriteString("example.com/x v1.0.0 h1:XXX=\n")
		fh.Close()
	}
	return copyTree(f.vendor, out)
}

// goSrc copia el fuente del fixture a un directorio temporal.
func goSrc(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "src")
	if err := copyTree(filepath.Join(gomodFx, "src"), dst); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestResolveGoModules(t *testing.T) {
	ctx := context.Background()
	src := goSrc(t)
	out := filepath.Join(t.TempDir(), "vendor")
	f := &fakeGo{vendor: filepath.Join(gomodFx, "vendor")}
	deps, err := ResolveGoModules(ctx, src, f, out, gomodFx)
	if err != nil {
		t.Fatal(err)
	}
	if f.gotSource != src {
		t.Errorf("fuente = %s", f.gotSource)
	}
	names := []string{}
	for _, d := range deps {
		names = append(names, d.Name)
	}
	// Ordenadas por hash: Upper (9nu…), a (G0a…), old→new (rxV…); los
	// locales al final.
	if strings.Join(names, ",") != "example.com/Upper,example.com/a,example.com/old,example.com/local" {
		t.Fatalf("orden = %v", names)
	}
	up := deps[0]
	if up.Version != "v0.1.0" || up.URL != "https://proxy.golang.org/example.com/!upper/@v/v0.1.0.zip" ||
		up.Hash != "h1:9nuqMmh5mBXmqWdu0UYd1Z1ZhpcR3UOu3u8YVs8KNyM=" || len(up.SHA256) != 64 {
		t.Errorf("Upper = %+v", up)
	}
	old := deps[2]
	if old.Version != "v1.0.0" || old.URL != "https://proxy.golang.org/example.com/new/@v/v1.1.0.zip" ||
		old.Hash != "h1:rxVsGxduhVClJe72iiLGmjtlDcvPWGRjW8fPP+FSKz8=" {
		t.Errorf("reemplazo hacia otro módulo = %+v", old)
	}
	if loc := deps[3]; !loc.Local() || loc.Version == "" {
		t.Errorf("reemplazo local = %+v", loc)
	}
	if err := (&lock.Entry{SourceDateEpoch: 1, LicenseSHA256: strings.Repeat("a", 64), Deps: deps}).Validate(); err != nil {
		t.Errorf("la lista no es un lockfile válido: %v", err)
	}
	// Reproducible: dos corridas dan el mismo árbol.
	out2 := filepath.Join(t.TempDir(), "vendor")
	if _, err := ResolveGoModules(ctx, goSrc(t), &fakeGo{vendor: filepath.Join(gomodFx, "vendor")}, out2, gomodFx); err != nil {
		t.Fatal(err)
	}
	a, _ := TreeSHA256(out)
	b, _ := TreeSHA256(out2)
	if a != b {
		t.Error("el vendor/ no es reproducible")
	}
}

// El vendor/ que traiga el fuente no se usa: aunque esté alterado, el árbol
// resultante es el regenerado y verificado (specs/013, research D4).
func TestResolveGoModulesIgnoresUpstreamVendor(t *testing.T) {
	vendor := filepath.Join(gomodFx, "vendor")
	src := goSrc(t)
	if err := copyTree(vendor, filepath.Join(src, "vendor")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "vendor", "modules.txt"), []byte("# example.com/evil v9.9.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "vendor")
	deps, err := ResolveGoModules(context.Background(), src, &fakeGo{vendor: vendor}, out, gomodFx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range deps {
		if d.Name == "example.com/evil" {
			t.Error("tomó un módulo del vendor/ de upstream")
		}
	}
	want, _ := TreeSHA256(vendor)
	if got, _ := TreeSHA256(out); got != want {
		t.Errorf("árbol = %s, quiero el regenerado %s", got, want)
	}
}

func TestGoFetchEnvDisablesWorkspace(t *testing.T) {
	if !slices.Contains(GoFetchEnv, "GOWORK=off") || !slices.Contains(GoFetchEnv, "GOFLAGS=-mod=mod") {
		t.Errorf("GoFetchEnv = %v", GoFetchEnv)
	}
}

func TestResolveGoModulesFailures(t *testing.T) {
	ctx := context.Background()
	vendor := filepath.Join(gomodFx, "vendor")
	cases := map[string]struct {
		prep func(t *testing.T, src string) (vendor string, cache string)
		f    func(v string) *fakeGo
		want string
	}{
		"hash distinto": {
			prep: func(t *testing.T, src string) (string, string) {
				sum, _ := os.ReadFile(filepath.Join(src, "go.sum"))
				os.WriteFile(filepath.Join(src, "go.sum"), []byte(strings.Replace(string(sum),
					"h1:G0apv+yTT0tofFHVnJvq4xebXWC2VEj30o/JPcRcYVU=", "h1:BADBADBADBADBADBADBADBADBADBADBADBADBADBADB=", 1)), 0o644)
				return vendor, gomodFx
			},
			want: "módulo example.com/a@v1.0.0: go.sum dice h1:BADBAD",
		},
		"fuera de go.sum": {
			prep: func(t *testing.T, src string) (string, string) {
				sum, _ := os.ReadFile(filepath.Join(src, "go.sum"))
				var keep []string
				for _, l := range strings.Split(string(sum), "\n") {
					if !strings.HasPrefix(l, "example.com/Upper v0.1.0 h1:") {
						keep = append(keep, l)
					}
				}
				os.WriteFile(filepath.Join(src, "go.sum"), []byte(strings.Join(keep, "\n")), 0o644)
				return vendor, gomodFx
			},
			want: "módulo example.com/Upper@v0.1.0: no está en go.sum",
		},
		"zip ausente de la caché": {
			prep: func(t *testing.T, src string) (string, string) { return vendor, t.TempDir() },
			want: "módulo example.com/Upper@v0.1.0: go no dejó",
		},
		"go.sum modificado": {
			prep: func(t *testing.T, src string) (string, string) { return vendor, gomodFx },
			f:    func(v string) *fakeGo { return &fakeGo{vendor: v, touchSum: true} },
			want: "go.sum cambió al vendorizar: upstream no lo tiene completo",
		},
		"sin módulos externos": {
			prep: func(t *testing.T, src string) (string, string) {
				v := filepath.Join(t.TempDir(), "v")
				os.MkdirAll(filepath.Join(v, "example.com/local"), 0o755)
				os.WriteFile(filepath.Join(v, "modules.txt"), []byte("# example.com/local v0.0.0 => ./local\n## explicit\nexample.com/local\n"), 0o644)
				return v, gomodFx
			},
			want: "no hay módulos externos que vendorizar; quita deps del manifiesto",
		},
		"go falla": {
			prep: func(t *testing.T, src string) (string, string) { return vendor, gomodFx },
			f:    func(v string) *fakeGo { return &fakeGo{vendor: v, err: errors.New("proxy caído")} },
			want: "go mod vendor: proxy caído",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src := goSrc(t)
			v, cache := c.prep(t, src)
			f := &fakeGo{vendor: v}
			if c.f != nil {
				f = c.f(v)
			}
			_, err := ResolveGoModules(ctx, src, f, filepath.Join(t.TempDir(), "vendor"), cache)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v\nse esperaba %q", err, c.want)
			}
		})
	}
	var hm *HashMismatchError
	src := goSrc(t)
	sum, _ := os.ReadFile(filepath.Join(src, "go.sum"))
	os.WriteFile(filepath.Join(src, "go.sum"), []byte(strings.Replace(string(sum),
		"h1:G0apv+yTT0tofFHVnJvq4xebXWC2VEj30o/JPcRcYVU=", "h1:BAD=", 1)), 0o644)
	_, err := ResolveGoModules(ctx, src, &fakeGo{vendor: vendor}, filepath.Join(t.TempDir(), "vendor"), gomodFx)
	if !errors.As(err, &hm) || hm.Name != "example.com/a@v1.0.0" {
		t.Errorf("se esperaba HashMismatchError: %v", err)
	}
}
