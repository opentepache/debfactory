package stats

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	// ConfigPath es la configuración en la PC de publicación. Sin ella la
	// función está apagada (FR-025).
	ConfigPath = "/srv/debfactory/stats/config.yaml"
	// SiteConfigPath es la de opentepache-site: dice cuál es el bucket público.
	SiteConfigPath = "/srv/debfactory/site/config.yaml"
)

// ErrNotConfigured indica que no hay archivo de configuración.
var ErrNotConfigured = errors.New("stats: sin configurar")

// DefaultClients son los programas que cuentan como APT (research D2).
var DefaultClients = []string{"Debian APT-HTTP/%", "Debian Apt-Cacher-NG/%"}

// Config es la configuración de las estadísticas (data-model §1). El token no
// va aquí.
type Config struct {
	Schema   int      `yaml:"schema"`
	Provider string   `yaml:"provider"`
	Zone     string   `yaml:"zone"`
	Host     string   `yaml:"host"`
	Clients  []string `yaml:"clients"`
	// Backup es el destino de rclone de la copia del historial: un bucket
	// privado. Vacío = sin copia.
	Backup string `yaml:"backup"`
}

var (
	zoneRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
	hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

// LoadConfig lee y valida la configuración; ErrNotConfigured si no existe.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotConfigured
	}
	if err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("stats: %s: %w", path, err)
	}
	if c.Clients == nil {
		c.Clients = DefaultClients
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("stats: %s: %w", path, err)
	}
	return &c, nil
}

func (c *Config) validate() error {
	switch {
	case c.Schema != Schema:
		return fmt.Errorf("schema: %d; se admite %d", c.Schema, Schema)
	case c.Provider != "cloudflare":
		return fmt.Errorf("provider: %q; se admite cloudflare", c.Provider)
	case !zoneRe.MatchString(c.Zone):
		return fmt.Errorf("zone: %q no es un id de zona (32 hexadecimales)", c.Zone)
	case !hostRe.MatchString(c.Host):
		return fmt.Errorf("host: %q no es un nombre de host (sin esquema ni ruta)", c.Host)
	case len(c.Clients) == 0:
		return errors.New("clients: hace falta al menos un patrón")
	case c.Backup != "" && !strings.Contains(c.Backup, ":"):
		return fmt.Errorf("backup: %q no es un destino de rclone (remoto:bucket)", c.Backup)
	}
	for _, p := range c.Clients {
		if p == "" || strings.HasPrefix(p, "%") {
			return fmt.Errorf("clients: %q coincidiría con cualquier programa", p)
		}
	}
	return nil
}

// CheckBackup rechaza una copia dentro de un destino público de sitePath (la
// configuración de opentepache-site): el detalle no se publica (FR-019).
func (c *Config) CheckBackup(sitePath string) error {
	if c.Backup == "" {
		return nil
	}
	data, err := os.ReadFile(sitePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stats: no se pudo comprobar que la copia no es pública: %w", err)
	}
	var site struct {
		Destinations map[string]struct {
			Remote string `yaml:"remote"`
		} `yaml:"destinations"`
	}
	if err := yaml.Unmarshal(data, &site); err != nil {
		return fmt.Errorf("stats: %s: %w", sitePath, err)
	}
	backup := strings.TrimRight(c.Backup, "/")
	for name, d := range site.Destinations {
		if pub := strings.TrimRight(d.Remote, "/"); pub != "" && (backup == pub || strings.HasPrefix(backup, pub+"/")) {
			return fmt.Errorf("stats: backup: %s está en el destino público %q; usa un bucket privado", c.Backup, name)
		}
	}
	return nil
}
