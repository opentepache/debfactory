package stats

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

const token = "secreto-de-prueba-0123456789"

type request struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

// fakeCF responde con las respuestas dadas, en orden; la última se repite.
func fakeCF(t *testing.T, answers ...string) (*Cloudflare, *[]request) {
	t.Helper()
	var reqs []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("User-Agent") != "debfactory" {
			t.Errorf("encabezados: %v", r.Header)
		}
		var q request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		reqs = append(reqs, q)
		a := answers[min(len(reqs), len(answers))-1]
		if code, ok := map[string]int{"502": 502, "403": 403}[a]; ok {
			http.Error(w, "rechazado: "+token, code)
			return
		}
		w.Write([]byte(a))
	}))
	t.Cleanup(srv.Close)
	cfg := &Config{Zone: zoneID, Host: "apt.example.org", Clients: DefaultClients}
	c, err := NewCloudflare(cfg, srv.URL, token+"\n")
	if err != nil {
		t.Fatal(err)
	}
	c.waits = []time.Duration{0, 0, 0}
	return c, &reqs
}

func zones(s string) string { return `{"data":{"viewer":{"zones":[` + s + `]}},"errors":null}` }

func limits(fields string) string {
	return zones(`{"settings":{"httpRequestsAdaptiveGroups":{"enabled":true,"availableFields":[` + fields + `],"maxPageSize":2,"maxDuration":86400,"notOlderThan":2678400}}}`)
}

const groups = `{"httpRequestsAdaptiveGroups":[
 {"count":3,"avg":{"sampleInterval":1},"dimensions":{"clientRequestPath":"/pool/a.deb"}},
 {"count":10,"avg":{"sampleInterval":10},"dimensions":{"clientRequestPath":"/pool/b.deb"}}]}`

func TestCloudflareLimits(t *testing.T) {
	c, _ := fakeCF(t, limits(`"count","dimensions_userAgent"`))
	l, err := c.Limits(context.Background())
	if err != nil || l != (Limits{31 * 24 * time.Hour, 24 * time.Hour, 2, true}) {
		t.Errorf("%+v %v", l, err)
	}
	c, _ = fakeCF(t, limits(`"count","dimensions_userAgentOS"`))
	if l, err := c.Limits(context.Background()); err != nil || l.CanFilter {
		t.Errorf("sin userAgent: %+v %v", l, err)
	}
	c, _ = fakeCF(t, zones(`{"settings":{"httpRequestsAdaptiveGroups":{"enabled":false}}}`))
	if _, err := c.Limits(context.Background()); err == nil {
		t.Error("conjunto no disponible")
	}
	c, _ = fakeCF(t, zones(``))
	if _, err := c.Limits(context.Background()); err == nil || !strings.Contains(err.Error(), "no hay acceso") {
		t.Errorf("sin zona: %v", err)
	}
}

func TestCloudflarePaths(t *testing.T) {
	c, reqs := fakeCF(t, limits(`"dimensions_userAgent"`), zones(groups))
	ctx := context.Background()
	if _, err := c.Limits(ctx); err != nil {
		t.Fatal(err)
	}
	from := day("2026-12-19")
	for _, apt := range []bool{false, true} {
		n, err := c.Paths(ctx, from, from.AddDate(0, 0, 1), apt)
		if err != nil || n.ByPath["/pool/a.deb"] != 3 || n.ByPath["/pool/b.deb"] != 10 || !n.Estimated || !n.Truncated {
			t.Errorf("%+v %v", n, err)
		}
	}
	all, apt := (*reqs)[1], (*reqs)[2]
	if all.Variables["from"] != "2026-12-19T00:00:00Z" || all.Variables["to"] != "2026-12-20T00:00:00Z" || all.Variables["zone"] != zoneID {
		t.Errorf("variables = %v", all.Variables)
	}
	if strings.Contains(all.Query, "userAgent") || !strings.Contains(all.Query, `clientRequestPath_like: "/pool/%.deb"`) || !strings.Contains(all.Query, "limit: 2,") {
		t.Errorf("consulta de todas:\n%s", all.Query)
	}
	if apt.Variables["client0"] != "Debian APT-HTTP/%" || !strings.Contains(apt.Query, "OR: [{userAgent_like: $client0}, {userAgent_like: $client1}]") {
		t.Errorf("consulta con APT:\n%s\n%v", apt.Query, apt.Variables)
	}
	// FR-011: la única columna es la ruta; el programa solo filtra.
	for _, q := range *reqs {
		if strings.Contains(q.Query, "settings") {
			continue
		}
		m := regexp.MustCompile(`dimensions \{([^}]*)\}`).FindAllStringSubmatch(q.Query, -1)
		if len(m) != 1 || strings.TrimSpace(m[0][1]) != "clientRequestPath" {
			t.Errorf("columnas = %v", m)
		}
		if bad := regexp.MustCompile(`(?i)clientIP|country|asn|referer`).FindString(q.Query); bad != "" {
			t.Errorf("la consulta pide %s", bad)
		}
	}
}

func TestCloudflareErrors(t *testing.T) {
	ctx := context.Background()
	ok := limits(`"dimensions_userAgent"`)
	for _, tt := range []struct {
		name    string
		answers []string
		calls   int
		fails   bool
	}{
		{"pasajero", []string{"502", "502", ok}, 3, false},
		{"persistente", []string{"502"}, 4, true},
		{"permiso", []string{"403"}, 1, true},
		{"errors", []string{`{"data":null,"errors":[{"message":"no puedes ` + token + `"}]}`}, 1, true},
	} {
		c, reqs := fakeCF(t, tt.answers...)
		_, err := c.Limits(ctx)
		if (err != nil) != tt.fails || len(*reqs) != tt.calls {
			t.Errorf("%s: %d consultas, %v", tt.name, len(*reqs), err)
		}
		if err != nil && strings.Contains(err.Error(), token) {
			t.Errorf("%s: el error trae el token: %v", tt.name, err)
		}
	}
}

func TestNewCloudflare(t *testing.T) {
	for _, api := range []string{"https://example.org/graphql", "http://api.cloudflare.com/client/v4/graphql", "http://127.0.0.1.example.org/", CloudflareAPI + "x"} {
		if _, err := NewCloudflare(&Config{}, api, token); err == nil {
			t.Errorf("se admitió %s", api)
		}
	}
	if _, err := NewCloudflare(&Config{}, CloudflareAPI, " \n"); err == nil {
		t.Error("token vacío")
	}
	if _, err := NewCloudflare(&Config{}, CloudflareAPI, token); err != nil {
		t.Error(err)
	}
}
