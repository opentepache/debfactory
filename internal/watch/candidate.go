package watch

import "time"

// Candidate es la versión que el detector propone (data-model.md §4).
type Candidate struct {
	From, To    string // versión del manifiesto en main y versión nueva
	Tag         string
	PublishedAt time.Time
	NotesURL    string
	Assets      []string
	Digests     map[string]string
	// Advisories son los avisos de seguridad que la candidata corrige
	// (specs/016-security-cooldown, FR-001); vacía en una candidata normal.
	Advisories []Advisory
}

// Security indica una candidata de seguridad.
func (c *Candidate) Security() bool { return len(c.Advisories) > 0 }

// Waiting es una versión estable más nueva que aún no cumple la espera
// (FR-004a); Eligible es cuándo la cumplirá. Security indica que espera la
// de seguridad (specs/016); la pone quien llama, que conoce los avisos.
type Waiting struct {
	Version  string
	Eligible time.Time
	Security bool
}

// Constant es una espera igual para todas las versiones.
func Constant(d time.Duration) func(string) time.Duration {
	return func(string) time.Duration { return d }
}

// Pick elige la candidata entre los releases de upstream (research D6): la
// versión estable más alta, mayor que current, publicada hace al menos su
// espera (wait, por versión: specs/016). waiting es la versión estable más
// alta que todavía espera y que supera a la candidata (o a current si no hay
// candidata); sirve para el resumen del ciclo. next es el momento más
// temprano en que alguna versión en espera cumplirá la suya (cero si no hay
// ninguna), para la revisión al cumplir la espera (specs/016, FR-014).
func Pick(current, tagTmpl string, ignoreFlag bool, releases []Release, now time.Time, wait func(version string) time.Duration) (cand *Candidate, waiting *Waiting, next time.Time) {
	type pending struct {
		v        string
		eligible time.Time
	}
	var waits []pending
	for _, r := range releases {
		v, reason := Stable(r, tagTmpl, ignoreFlag)
		if reason != "" || Compare(v, current) <= 0 || r.PublishedAt.IsZero() {
			continue
		}
		eligible := r.PublishedAt.Add(wait(v))
		if eligible.After(now) {
			waits = append(waits, pending{v, eligible})
			continue
		}
		if cand == nil || Compare(v, cand.To) > 0 {
			cand = &Candidate{From: current, To: v, Tag: r.Tag, PublishedAt: r.PublishedAt, NotesURL: r.URL,
				Assets: r.Assets, Digests: r.Digests}
		}
	}
	for _, p := range waits {
		// Solo cuentan las que superan a la candidata: las demás nunca se
		// propondrán.
		if cand != nil && Compare(p.v, cand.To) <= 0 {
			continue
		}
		if waiting == nil || Compare(p.v, waiting.Version) > 0 {
			waiting = &Waiting{Version: p.v, Eligible: p.eligible}
		}
		if next.IsZero() || p.eligible.Before(next) {
			next = p.eligible
		}
	}
	return cand, waiting, next
}
