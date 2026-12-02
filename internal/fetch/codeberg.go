package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"strings"
	"time"
)

// Codeberg consulta la API pública de Forgejo de codeberg.org (sin token).
// API es la base (por defecto https://codeberg.org/api/v1; los tests la
// cambian). Para debfactory, de Codeberg solo cuentan los tags: el artefacto
// sale de sus releases o del sitio de descargas de upstream, verificado por
// checksums o firma (constitución III).
type Codeberg struct {
	Client *http.Client
	API    string
}

// Tag es un tag de un repositorio de Codeberg con la fecha de su commit.
type Tag struct {
	Name    string
	Created time.Time
}

// Release devuelve la fecha del commit del tag (es el SOURCE_DATE_EPOCH del
// build); sin assets: los releases de Codeberg no se consultan.
func (c *Codeberg) Release(ctx context.Context, repo, tag string) (*Release, error) {
	var body struct {
		Name   string `json:"name"`
		Commit struct {
			Created time.Time `json:"created"`
		} `json:"commit"`
	}
	status, err := c.getJSON(ctx, "/repos/"+repo+"/tags/"+neturl.PathEscape(tag), &body)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("API de Codeberg: %s no tiene el tag %s (HTTP %d)", repo, tag, status)
	}
	if body.Commit.Created.IsZero() {
		return nil, fmt.Errorf("API de Codeberg: el tag %s de %s no tiene fecha de commit", tag, repo)
	}
	return &Release{PublishedAt: body.Commit.Created, FromTag: true}, nil
}

// Tags devuelve los tags más recientes de repo (la primera página, que la API
// ordena del más nuevo al más viejo).
func (c *Codeberg) Tags(ctx context.Context, repo string) ([]Tag, error) {
	var body []struct {
		Name   string `json:"name"`
		Commit struct {
			Created time.Time `json:"created"`
		} `json:"commit"`
	}
	status, err := c.getJSON(ctx, "/repos/"+repo+"/tags?limit=50", &body)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("API de Codeberg: tags de %s: HTTP %d", repo, status)
	}
	out := make([]Tag, 0, len(body))
	for _, t := range body {
		out = append(out, Tag{Name: t.Name, Created: t.Commit.Created})
	}
	return out, nil
}

// getJSON hace un GET a la API y decodifica el cuerpo si es 200.
func (c *Codeberg) getJSON(ctx context.Context, path string, v any) (int, error) {
	api := c.API
	if api == "" {
		api = "https://codeberg.org/api/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "debfactory")
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("API de Codeberg: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return 0, fmt.Errorf("API de Codeberg: respuesta ilegible: %w", err)
	}
	return http.StatusOK, nil
}

// CodebergFileURL es la URL del archivo p del repo al tag exacto.
func CodebergFileURL(repo, tag, p string) string {
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = neturl.PathEscape(s)
	}
	return "https://codeberg.org/" + repo + "/raw/tag/" + neturl.PathEscape(tag) + "/" + strings.Join(segs, "/")
}
