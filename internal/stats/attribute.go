package stats

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"debfactory/internal/repo"
)

// Artifact es el .deb al que corresponde una ruta del pool.
type Artifact struct{ Package, Version, Arch string }

// Publication es una versión publicada y cuándo.
type Publication struct {
	Package, Version string
	Time             time.Time
}

// Index atribuye las rutas del pool con la auditoría, que registra todo lo que
// se publicó alguna vez: también lo purgado y lo retirado (FR-002).
type Index struct {
	bySHA        map[string]Artifact // nivel 1: <sha256>.deb
	byFile       map[string]Artifact // nivel 2: <paquete>_<versión>_<arch>.deb
	Publications []Publication
}

// AuditPath es la copia de la auditoría en la PC.
func AuditPath(dataDir string) string { return filepath.Join(dataDir, "ci", "audit.jsonl") }

// StatePath es la copia del estado publicado en la PC.
func StatePath(dataDir string) string { return filepath.Join(dataDir, "ci", "state.yaml") }

// LoadIndex lee la auditoría. No usa el lector de internal/ci, que importa
// este paquete para avisar de los atrasos.
func LoadIndex(path string) (*Index, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("stats: auditoría: %w", err)
	}
	defer f.Close()
	ix := &Index{bySHA: map[string]Artifact{}, byFile: map[string]Artifact{}}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 16<<20)
	for n := 1; sc.Scan(); n++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var e struct {
			Time    time.Time             `json:"time"`
			Op      string                `json:"op"`
			Package string                `json:"package"`
			Version string                `json:"version"`
			Debs    map[string]string     `json:"debs"`
			Builds  map[string]repo.Build `json:"builds"`
		}
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("stats: auditoría: línea %d: %w", n, err)
		}
		for arch, sha := range e.Debs {
			ix.bySHA[sha] = Artifact{e.Package, e.Version, arch}
		}
		for _, b := range e.Builds {
			for arch, sha := range b.Debs {
				a := Artifact{e.Package, b.Version, arch}
				ix.bySHA[sha] = a
				ix.byFile[repo.DebFile(e.Package, b.Version, arch)] = a
			}
		}
		if e.Op == "publish" || e.Op == "import" {
			ix.Publications = append(ix.Publications, Publication{e.Package, e.Version, e.Time})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("stats: auditoría: %w", err)
	}
	return ix, nil
}

var poolPath = regexp.MustCompile(`^/pool/[a-z0-9-]+/[a-z0-9]+/([a-z0-9][a-z0-9.+-]+)/([^/]+\.deb)$`)

// Lookup dice a qué .deb corresponde una ruta. El paquete de la ruta tiene que
// ser el de la auditoría. APT pide los nombres de nivel 2 con «~» y «+»
// codificados (%7e, %2b).
func (ix *Index) Lookup(path string) (Artifact, bool) {
	path, err := url.PathUnescape(path)
	if err != nil {
		return Artifact{}, false
	}
	m := poolPath.FindStringSubmatch(path)
	if m == nil {
		return Artifact{}, false
	}
	a, ok := ix.byFile[m[2]]
	if !ok {
		a, ok = ix.bySHA[strings.TrimSuffix(m[2], ".deb")]
	}
	return a, ok && a.Package == m[1]
}

// Has indica si el paquete se publicó alguna vez.
func (ix *Index) Has(pkg string) bool {
	for _, p := range ix.Publications {
		if p.Package == pkg {
			return true
		}
	}
	return false
}
