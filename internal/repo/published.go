package repo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"debfactory/internal/config"
	"debfactory/internal/fetch"
)

// FetchPublishedDeb baja a dir el .deb de nivel 1 ya publicado de name
// version para arch (ampliación a una suite nueva; specs/010, D1): busca su
// Filename por sha256 en el índice Packages de una suite donde ya está
// publicado y comprueba el sha256 contra el estado del checkout antes de
// devolverlo. El índice no se verifica con firma: la autoridad es el sha256
// del estado firmado y auditado que trae el checkout.
func FetchPublishedDeb(ctx context.Context, c *http.Client, cfg *config.Config, st *State, name, version, arch, dir string) (string, error) {
	p, ok := st.Find(name, version)
	if !ok {
		return "", fmt.Errorf("%s %s no está publicado en %s; --published solo sirve para ampliar una versión publicada", name, version, StateFile)
	}
	if p.Level2() {
		return "", fmt.Errorf("%s %s es de nivel 2: cada suite tiene su .deb y una ampliación lo compila", name, version)
	}
	want := p.Debs[arch]
	if want == "" {
		return "", fmt.Errorf("%s %s no tiene un .deb publicado para %s", name, version, arch)
	}
	if len(p.Suites) == 0 {
		return "", fmt.Errorf("%s %s no tiene suites publicadas", name, version)
	}
	base := strings.TrimRight(cfg.Repo.URL, "/")
	component := cfg.Repo.Component
	if component == "" {
		component = "main"
	}
	if c == nil {
		c = http.DefaultClient
	}
	var file string
	var errs []string
	for _, su := range p.Suites {
		idx, err := packagesIndex(ctx, c, fmt.Sprintf("%s/dists/%s/%s/binary-%s/Packages", base, su, component, arch))
		if err != nil {
			errs = append(errs, su+": "+err.Error())
			continue
		}
		if file = filenameBySHA(idx, name, want); file != "" {
			break
		}
		errs = append(errs, su+": el índice no tiene el .deb con sha256 "+want)
	}
	if file == "" {
		return "", fmt.Errorf("no se encontró el .deb publicado de %s %s %s en %s: %s", name, version, arch, base, strings.Join(errs, "; "))
	}
	b, err := httpGet(ctx, c, base+"/"+file)
	if err != nil {
		return "", fmt.Errorf("%s: %v", file, err)
	}
	if got := fetch.SHA256(b); got != want {
		return "", &fetch.HashMismatch{URL: base + "/" + file, Expected: want, Got: got}
	}
	dst := filepath.Join(dir, path.Base(file))
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

// packagesIndex baja Packages, o Packages.gz si no está sin comprimir.
func packagesIndex(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	b, err := httpGet(ctx, c, url)
	if err == nil {
		return b, nil
	}
	gz, gerr := httpGet(ctx, c, url+".gz")
	if gerr != nil {
		return nil, err
	}
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(r, 256<<20))
}

// filenameBySHA devuelve el Filename del párrafo de name con ese SHA256.
func filenameBySHA(index []byte, name, sha string) string {
	sc := bufio.NewScanner(bytes.NewReader(index))
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	var pkg, file, got string
	match := func() bool { return pkg == name && got == sha && file != "" }
	for sc.Scan() {
		l := sc.Text()
		if l == "" {
			if match() {
				return file
			}
			pkg, file, got = "", "", ""
			continue
		}
		k, v, _ := strings.Cut(l, ": ")
		switch k {
		case "Package":
			pkg = v
		case "Filename":
			file = v
		case "SHA256":
			got = v
		}
	}
	if match() {
		return file
	}
	return ""
}

func httpGet(ctx context.Context, c *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "debfactory")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<30))
}
