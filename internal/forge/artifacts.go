package forge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"debfactory/internal/redact"
)

// Artifact es un artefacto de una ejecución de GitHub Actions.
type Artifact struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size_in_bytes"`
	Expired bool   `json:"expired"`
	// Digest es "sha256:<hex>" del zip; la API puede no darlo.
	Digest string `json:"digest"`
}

// RunArtifacts devuelve los artefactos de una ejecución. Si un job repetido
// volvió a subir el suyo, queda solo el más reciente (el id mayor). Falla si
// la lista llega incompleta.
func (c *Client) RunArtifacts(ctx context.Context, runID string) ([]Artifact, error) {
	var out []Artifact
	index := map[string]int{}
	seen, total := 0, 0
	path := c.repoPath("/actions/runs/%s/artifacts?per_page=100", url.PathEscape(runID))
	for path != "" {
		var page struct {
			Total     int        `json:"total_count"`
			Artifacts []Artifact `json:"artifacts"`
		}
		next, err := c.do(ctx, http.MethodGet, path, nil, &page)
		if err != nil {
			return nil, err
		}
		total = page.Total
		seen += len(page.Artifacts)
		for _, a := range page.Artifacts {
			if i, ok := index[a.Name]; !ok {
				index[a.Name] = len(out)
				out = append(out, a)
			} else if a.ID > out[i].ID {
				out[i] = a
			}
		}
		path = next
	}
	if seen != total {
		return nil, fmt.Errorf("forge: la lista de artefactos de la ejecución %s llegó incompleta (%d de %d)", runID, seen, total)
	}
	return out, nil
}

// DownloadArtifact copia en w el zip de un artefacto. La API responde con una
// redirección a una URL firmada de otro dominio: net/http no reenvía allí el
// token, y la URL (que da acceso) nunca sale en un error. El plazo lo pone
// ctx: el del cliente normal incluye el cuerpo y es corto para un .deb grande.
func (c *Client) DownloadArtifact(ctx context.Context, id int64, w io.Writer) error {
	path := c.repoPath("/actions/artifacts/%d/zip", id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base.String()+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", UserAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	client := &http.Client{Transport: c.http.Transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return errors.New("demasiadas redirecciones")
		}
		if r.URL.Scheme != c.base.Scheme {
			return errors.New("redirección a una URL sin https")
		}
		return nil
	}}
	fail := func(err error) error {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // sin la URL
		}
		return fmt.Errorf("forge: GET %s: %s", path, redact.String(err.Error(), c.token))
	}
	resp, err := client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var msg struct {
			Message string `json:"message"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		json.Unmarshal(b, &msg)
		c.noteRate(resp.Header)
		if rl := rateLimited(resp, msg.Message, c.rate); rl != nil {
			rl.Method, rl.Path = http.MethodGet, path
			return rl
		}
		return &APIError{Method: http.MethodGet, Path: path, Status: resp.StatusCode, Message: redact.String(msg.Message, c.token)}
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		return fail(err)
	}
	return nil
}

// Attestations devuelve los bundles de sigstore de las atestaciones de repo
// para un digest sha256; sin atestaciones (404), una lista vacía. Como
// fetch.GitHub.Attestations, solo usa los bundles que vienen en la respuesta.
func (c *Client) Attestations(ctx context.Context, repo, sha256 string) ([]json.RawMessage, error) {
	if !repoNameRe.MatchString(repo) {
		return nil, fmt.Errorf("forge: repositorio inválido %q", repo)
	}
	var out struct {
		Attestations []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"attestations"`
	}
	if _, err := c.do(ctx, http.MethodGet, "/repos/"+repo+"/attestations/sha256:"+sha256, nil, &out); err != nil {
		if IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	var bundles []json.RawMessage
	for _, a := range out.Attestations {
		if len(a.Bundle) > 0 && string(a.Bundle) != "null" {
			bundles = append(bundles, a.Bundle)
		}
	}
	return bundles, nil
}
