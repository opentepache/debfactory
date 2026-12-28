package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/stats"
)

func runStats(args ...string) (int, string) {
	var out bytes.Buffer
	code := run(context.Background(), append([]string{"stats"}, args...), &out, &out)
	return code, out.String()
}

func TestStats(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	const secret = "secreto-de-prueba"
	sha := strings.Repeat("a", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		zone := `{"httpRequestsAdaptiveGroups":[{"count":2,"avg":{"sampleInterval":1},"dimensions":{"clientRequestPath":"/pool/main/f/fd/` + sha + `.deb"}}]}`
		if strings.Contains(string(body), "settings") {
			zone = `{"settings":{"httpRequestsAdaptiveGroups":{"enabled":true,"availableFields":["dimensions_userAgent"],"maxPageSize":100,"maxDuration":86400,"notOlderThan":345600}}}`
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"viewer": map[string]any{"zones": []any{json.RawMessage(zone)}}}})
	}))
	defer srv.Close()
	statsAPI = srv.URL
	defer func() { statsAPI = stats.CloudflareAPI }()
	t.Setenv("CREDENTIALS_DIRECTORY", "")

	cfg := filepath.Join(dir, "config.yaml")
	base := []string{"--config", cfg, "--site-config", filepath.Join(dir, "site.yaml"), "--data", dir}
	collect := append([]string{"collect"}, base...)
	if code, out := runStats(collect...); code != 0 || out != "stats: sin configurar\n" {
		t.Fatalf("sin configurar: %d %q", code, out)
	}
	write("config.yaml", "schema: 1\nprovider: cloudflare\nzone: 0123456789abcdef0123456789abcdef\nhost: apt.example.org\n", 0o644)
	if code, out := runStats(collect...); code != 2 || !strings.Contains(out, "falta el token") {
		t.Errorf("sin token: %d %q", code, out)
	}
	tok := write("open", secret, 0o644)
	if code, out := runStats(append(collect, "--token-file", tok)...); code != 2 || !strings.Contains(out, "chmod 600") {
		t.Errorf("token legible por otros: %d %q", code, out)
	}
	write("cred/token", secret, 0o400)
	t.Setenv("CREDENTIALS_DIRECTORY", filepath.Join(dir, "cred"))
	if code, out := runStats(append([]string{"check"}, base...)...); code != 0 || !strings.Contains(out, "conserva: 4 días") || !strings.Contains(out, "separar APT: sí") {
		t.Errorf("check: %d %q", code, out)
	}
	if code, out := runStats("report", "--data", dir); code != 1 || !strings.Contains(out, "ningún día") {
		t.Errorf("informe sin historial: %d %q", code, out)
	}
	write("ci/audit.jsonl", `{"time":"2026-01-01T00:00:00Z","op":"publish","package":"fd","version":"1.0-0~tepache1","debs":{"amd64":"`+sha+`"}}`+"\n", 0o644)
	code, out := runStats(collect...)
	if code != 0 || !strings.Contains(out, "2 descargas con APT, 0 de otros") || !strings.Contains(out, "0 pendientes; sin copia: configura backup") {
		t.Fatalf("collect: %d %q", code, out)
	}
	if strings.Contains(out, secret) {
		t.Error("la salida trae el token")
	}
	if code, out := runStats(collect...); code != 0 || !strings.HasPrefix(out, "stats: 0 días recogidos, 0 sin datos, 0 pendientes") {
		t.Errorf("repetir: %d %q", code, out)
	}
	if code, out := runStats("report", "--data", dir); code != 0 || !strings.Contains(out, "fd") {
		t.Errorf("informe: %d %q", code, out)
	}
	code, out = runStats("report", "--data", dir, "--package", "fd", "--json")
	var d stats.Detail
	if err := json.Unmarshal([]byte(out), &d); code != 0 || err != nil || d.Total == 0 {
		t.Errorf("detalle: %d %v %q", code, err, out)
	}
	write("site.yaml", "destinations: {r2: {remote: 'r2:publico'}}\n", 0o644)
	write("config.yaml", "schema: 1\nprovider: cloudflare\nzone: 0123456789abcdef0123456789abcdef\nhost: apt.example.org\nbackup: r2:publico/stats\n", 0o644)
	if code, out := runStats(collect...); code != 2 || !strings.Contains(out, "bucket privado") {
		t.Errorf("copia pública: %d %q", code, out)
	}
	for _, args := range [][]string{{}, {"x"}, {"report", "extra"}, {"report", "--days", "0", "--data", dir},
		{"report", "--package", "nada", "--data", dir}, {"collect", "--json"}} {
		if code, out := runStats(args...); code != 2 {
			t.Errorf("%v: %d %q", args, code, out)
		}
	}
}
