package stats

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"debfactory/internal/redact"
)

// CloudflareAPI es el único servidor al que se envía el token.
const CloudflareAPI = "https://api.cloudflare.com/client/v4/graphql"

// Cloudflare lee los totales de la API de analíticas (GraphQL), conjunto
// httpRequestsAdaptiveGroups (research D1).
type Cloudflare struct {
	cfg   *Config
	api   string
	token string
	http  *http.Client
	waits []time.Duration
	limit int // filas por respuesta; lo fija Limits
}

// maxRows acota las filas aunque el plan admita más.
const maxRows = 10000

// NewCloudflare crea la fuente. api es CloudflareAPI; un http://127.0.0.1 solo
// se admite para las pruebas.
func NewCloudflare(cfg *Config, api, token string) (*Cloudflare, error) {
	u, err := url.Parse(api)
	if err != nil || (api != CloudflareAPI && !(u.Scheme == "http" && u.Hostname() == "127.0.0.1")) {
		return nil, errors.New("stats: el token solo se envía a api.cloudflare.com")
	}
	if token = strings.TrimSpace(token); token == "" {
		return nil, errors.New("stats: el token está vacío")
	}
	return &Cloudflare{cfg: cfg, api: api, token: token, limit: maxRows,
		http: &http.Client{Timeout: time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirección inesperada") }},
		waits: []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second}}, nil
}

const limitsQuery = `query($zone: string) { viewer { zones(filter: {zoneTag: $zone}) {
  settings { httpRequestsAdaptiveGroups { enabled availableFields maxPageSize maxDuration notOlderThan } }
} } }`

// Limits implementa Source.
func (c *Cloudflare) Limits(ctx context.Context) (Limits, error) {
	var z struct {
		Settings struct {
			Groups struct {
				Enabled         bool     `json:"enabled"`
				AvailableFields []string `json:"availableFields"`
				MaxPageSize     int      `json:"maxPageSize"`
				MaxDuration     int64    `json:"maxDuration"`
				NotOlderThan    int64    `json:"notOlderThan"`
			} `json:"httpRequestsAdaptiveGroups"`
		} `json:"settings"`
	}
	if err := c.query(ctx, limitsQuery, map[string]any{"zone": c.cfg.Zone}, &z); err != nil {
		return Limits{}, err
	}
	g := z.Settings.Groups
	if !g.Enabled || g.MaxPageSize <= 0 || g.MaxDuration <= 0 || g.NotOlderThan <= 0 {
		return Limits{}, errors.New("stats: el plan de la zona no da acceso a los totales por ruta")
	}
	c.limit = min(g.MaxPageSize, maxRows)
	return Limits{Retention: time.Duration(g.NotOlderThan) * time.Second, MaxDuration: time.Duration(g.MaxDuration) * time.Second,
		MaxRows: c.limit, CanFilter: slices.Contains(g.AvailableFields, "dimensions_userAgent")}, nil
}

// pathsQuery arma la consulta. Los valores van siempre como variables. El
// programa es solo un filtro y la única columna es la ruta: la respuesta no
// trae nada de quien descarga (FR-011).
func (c *Cloudflare) pathsQuery(onlyAPT bool) (string, map[string]any) {
	vars := map[string]any{"zone": c.cfg.Zone, "host": c.cfg.Host}
	decl, filter := "", ""
	if onlyAPT {
		var or []string
		for i, p := range c.cfg.Clients {
			name := fmt.Sprintf("client%d", i)
			vars[name] = p
			decl += ", $" + name + ": string"
			or = append(or, "{userAgent_like: $"+name+"}")
		}
		filter = ", OR: [" + strings.Join(or, ", ") + "]"
	}
	return fmt.Sprintf(`query($zone: string, $host: string, $from: Time, $to: Time%s) { viewer { zones(filter: {zoneTag: $zone}) {
  httpRequestsAdaptiveGroups(limit: %d, filter: {datetime_geq: $from, datetime_lt: $to, clientRequestHTTPHost: $host,
    clientRequestHTTPMethodName: "GET", edgeResponseStatus: 200, clientRequestPath_like: "/pool/%%.deb"%s}) {
    count avg { sampleInterval } dimensions { clientRequestPath } }
} } }`, decl, c.limit, filter), vars
}

// Paths implementa Source.
func (c *Cloudflare) Paths(ctx context.Context, from, to time.Time, onlyAPT bool) (Counts, error) {
	q, vars := c.pathsQuery(onlyAPT)
	vars["from"], vars["to"] = from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339)
	var z struct {
		Groups []struct {
			Count int `json:"count"`
			Avg   struct {
				SampleInterval float64 `json:"sampleInterval"`
			} `json:"avg"`
			Dimensions struct {
				Path string `json:"clientRequestPath"`
			} `json:"dimensions"`
		} `json:"httpRequestsAdaptiveGroups"`
	}
	if err := c.query(ctx, q, vars, &z); err != nil {
		return Counts{}, err
	}
	out := Counts{ByPath: map[string]int{}, Truncated: len(z.Groups) >= c.limit}
	for _, g := range z.Groups {
		out.ByPath[g.Dimensions.Path] += g.Count
		out.Estimated = out.Estimated || g.Avg.SampleInterval > 1
	}
	return out, nil
}

// statusError es una respuesta HTTP que no es 200.
type statusError struct {
	code int
	body string
}

func (e *statusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.code, e.body) }

// apiError es una respuesta 200 con errores de GraphQL: repetirla da lo mismo.
type apiError struct{ msg string }

func (e *apiError) Error() string { return e.msg }

// query hace la consulta, con reintentos ante fallos pasajeros, y decodifica
// en zone la única zona de la respuesta.
func (c *Cloudflare) query(ctx context.Context, q string, vars map[string]any, zone any) error {
	body, err := json.Marshal(map[string]any{"query": q, "variables": vars})
	if err != nil {
		return err
	}
	for try := 0; ; try++ {
		err := c.post(ctx, body, zone)
		if err == nil {
			return nil
		}
		var se *statusError
		var ae *apiError
		final := errors.As(err, &ae) ||
			errors.As(err, &se) && se.code != http.StatusRequestTimeout && se.code != http.StatusTooManyRequests && se.code < 500
		if final || ctx.Err() != nil || try >= len(c.waits) {
			return fmt.Errorf("stats: Cloudflare: %s", redact.String(err.Error(), c.token))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.waits[try]):
		}
	}
}

func (c *Cloudflare) post(ctx context.Context, body []byte, zone any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.api, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "debfactory")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return &statusError{resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 300)]))}
	}
	var out struct {
		Data struct {
			Viewer struct {
				Zones []json.RawMessage `json:"zones"`
			} `json:"viewer"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return fmt.Errorf("respuesta ilegible: %w", err)
	}
	if len(out.Errors) > 0 {
		var msgs []string
		for _, e := range out.Errors {
			msgs = append(msgs, e.Message)
		}
		return &apiError{strings.Join(msgs, "; ")}
	}
	if len(out.Data.Viewer.Zones) != 1 {
		return &apiError{"no hay acceso a la zona configurada: revisa el permiso y el id de la zona"}
	}
	if err := json.Unmarshal(out.Data.Viewer.Zones[0], zone); err != nil {
		return &apiError{"respuesta con otro formato: " + err.Error()}
	}
	return nil
}
