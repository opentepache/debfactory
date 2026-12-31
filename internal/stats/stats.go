// Package stats mide las descargas de los .deb publicados con los totales que
// da el hosting: ni los paquetes ni los equipos de los usuarios envían nada
// (specs/018-download-stats).
//
// Una vez al día, Collect pide los días UTC terminados, atribuye cada ruta del
// pool a su paquete, versión y arquitectura, y guarda un archivo por día en
// <data>/stats/days. Solo hay totales: nunca se pide ni se guarda una IP, un
// país ni ningún dato por persona o por petición (FR-011).
package stats

import (
	"context"
	"time"
)

// Schema es la versión de los archivos de <data>/stats.
const Schema = 1

// Attribution es la versión de las reglas que reparten las rutas entre los
// paquetes. La 2 reconoce los nombres de nivel 2; los días anteriores no la
// llevan y se corrigen una vez (research D9).
const Attribution = 2

// Status es el resultado de un día. Los dos son finales: el archivo de un día
// no se vuelve a escribir.
type Status string

const (
	Complete Status = "complete"
	NoData   Status = "no_data" // el hosting ya no tenía el día
)

// Row son las descargas de una versión y arquitectura en un día.
type Row struct {
	Package string `json:"package"`
	Version string `json:"version"`
	Arch    string `json:"arch"`
	Apt     int    `json:"apt"`   // de clientes APT (Config.Clients)
	Other   int    `json:"other"` // las demás: navegadores, bots, pruebas propias
}

// Day es el archivo de un día (data-model §2).
type Day struct {
	Schema int    `json:"schema"`
	Day    string `json:"day"` // AAAA-MM-DD, UTC
	Status Status `json:"status"`
	// Filtered indica si el hosting permitió separar los clientes APT; si no,
	// Apt es 0 y todo va en Other.
	Filtered bool `json:"filtered"`
	// Estimated indica que alguna cifra salió de un muestreo.
	Estimated   bool      `json:"estimated"`
	CollectedAt time.Time `json:"collected_at"`
	Downloads   []Row     `json:"downloads"`
	// Unknown son descargas de rutas que no corresponden a ningún .deb
	// publicado.
	Unknown     int `json:"unknown"`
	Attribution int `json:"attribution,omitempty"`
}

// Totals suma las descargas del día.
func (d Day) Totals() (apt, other int) {
	for _, r := range d.Downloads {
		apt += r.Apt
		other += r.Other
	}
	return apt, other
}

// Limits es lo que el hosting permite consultar.
type Limits struct {
	Retention   time.Duration // antigüedad máxima de los datos
	MaxDuration time.Duration // intervalo máximo de una consulta
	MaxRows     int           // filas máximas de una respuesta
	CanFilter   bool          // se puede filtrar por programa (clientes APT)
}

// Counts son las descargas completas por ruta en un intervalo.
type Counts struct {
	ByPath    map[string]int
	Estimated bool
	// Truncated: la respuesta llenó el máximo de filas y puede faltar algo.
	Truncated bool
}

// Source es un hosting del que se leen totales (constitución IX: el proveedor
// se configura, no se codifica).
type Source interface {
	Limits(ctx context.Context) (Limits, error)
	// Paths cuenta las descargas completas de cada .deb en [from, to);
	// onlyAPT las limita a los clientes APT.
	Paths(ctx context.Context, from, to time.Time, onlyAPT bool) (Counts, error)
}

// date trunca t a su día UTC.
func date(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func dayString(t time.Time) string { return t.UTC().Format(time.DateOnly) }

func parseDay(s string) (time.Time, error) { return time.ParseInLocation(time.DateOnly, s, time.UTC) }
