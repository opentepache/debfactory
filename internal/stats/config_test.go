package stats

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const zoneID = "0123456789abcdef0123456789abcdef"

const goodConfig = "schema: 1\nprovider: cloudflare\nzone: " + zoneID + "\nhost: apt.example.org\n"

func writeFile(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if _, err := LoadConfig(path); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("sin archivo: %v", err)
	}
	c, err := LoadConfig(writeFile(t, path, goodConfig))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Clients, DefaultClients) || c.Backup != "" {
		t.Errorf("valores por defecto: %+v", c)
	}
	for text, want := range map[string]string{
		"":                              "schema",
		goodConfig + "token: x\n":       "token",
		goodConfig + "clients: []\n":    "clients",
		goodConfig + "clients: ['%']\n": "cualquier programa",
		goodConfig + "backup: /tmp/x\n": "rclone",
		strings.Replace(goodConfig, "schema: 1", "schema: 2", 1):                      "schema",
		strings.Replace(goodConfig, "cloudflare", "otro", 1):                          "provider",
		strings.Replace(goodConfig, zoneID, "abc", 1):                                 "zone",
		strings.Replace(goodConfig, "apt.example.org", "https://apt.example.org/", 1): "host",
	} {
		if _, err := LoadConfig(writeFile(t, path, text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v; se esperaba %q", text, err, want)
		}
	}
}

func TestCheckBackup(t *testing.T) {
	site := writeFile(t, filepath.Join(t.TempDir(), "site.yaml"),
		"data: /x\ndestinations:\n  r2: {remote: \"r2:publico\", public_url: \"https://x\"}\n")
	for backup, ok := range map[string]bool{"": true, "r2:privado/stats": true, "r2:publico2": true,
		"r2:publico": false, "r2:publico/": false, "r2:publico/stats": false} {
		if err := (&Config{Backup: backup}).CheckBackup(site); (err == nil) != ok {
			t.Errorf("%q: %v", backup, err)
		}
	}
	if err := (&Config{Backup: "r2:publico"}).CheckBackup(site + ".no"); err != nil {
		t.Errorf("sin opentepache-site: %v", err)
	}
}
