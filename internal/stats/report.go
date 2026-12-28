package stats

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"debfactory/internal/repo"
)

// Report es el informe privado de un periodo (specs/018, FR-014 a FR-016).
// Solo sale de los archivos de la PC: no usa la red.
type Report struct {
	From string `json:"from"`
	To   string `json:"to"`
	Days int    `json:"days"` // días del periodo
	// NoData, Missing, Estimated y Unfiltered dicen cuánto fiarse del total.
	NoData     []string `json:"no_data"`    // el hosting ya no los tenía
	Missing    []string `json:"missing"`    // aún sin recoger
	Estimated  []string `json:"estimated"`  // con alguna cifra de un muestreo
	Unfiltered []string `json:"unfiltered"` // sin separar los clientes APT
	Total      int      `json:"total"`      // con APT
	Other      int      `json:"other"`
	Unknown    int      `json:"unknown"`
	// Previous es el total del periodo anterior; nil si no hay historial
	// completo para comparar.
	Previous *int           `json:"previous"`
	Packages []PackageCount `json:"packages"`
	// Unused son los paquetes publicados hoy sin descargas en el periodo.
	Unused []string `json:"unused"`
	Peaks  []Peak   `json:"peaks"`
}

// PackageCount es el total de un paquete.
type PackageCount struct {
	Package  string `json:"package"`
	Apt      int    `json:"apt"`
	Other    int    `json:"other"`
	Previous *int   `json:"previous"`
}

// Peak es un día anormal de un paquete.
type Peak struct {
	Day     string `json:"day"`
	Package string `json:"package"`
	Apt     int    `json:"apt"`
}

// Detail es el informe de un paquete (FR-015).
type Detail struct {
	Package  string `json:"package"`
	From     string `json:"from"`
	To       string `json:"to"`
	Total    int    `json:"total"`
	Other    int    `json:"other"`
	Previous *int   `json:"previous"`
	// Published son las versiones publicadas en el periodo: un paquete que
	// saca muchas acumula más descargas con los mismos usuarios.
	Published []string `json:"published"`
	Versions  []Row    `json:"versions"`
	Notes     []string `json:"notes"`
}

// ErrNoHistory indica que todavía no se recogió ningún día.
var ErrNoHistory = fmt.Errorf("stats: todavía no hay ningún día recogido")

// period son los días [from, to] y lo que se leyó de ellos.
type period struct {
	from, to time.Time
	days     []Day
	missing  []string
}

func (s *Store) period(from, to time.Time) (period, error) {
	p := period{from: from, to: to}
	for t := from; !t.After(to); t = t.AddDate(0, 0, 1) {
		d, ok, err := s.Read(t)
		if err != nil {
			return p, err
		}
		if !ok {
			p.missing = append(p.missing, dayString(t))
			continue
		}
		p.days = append(p.days, d)
	}
	return p, nil
}

// comparable indica que el periodo está entero y separa los clientes APT.
func (p period) comparable() bool {
	for _, d := range p.days {
		if d.Status != Complete || !d.Filtered {
			return false
		}
	}
	return len(p.missing) == 0
}

func (p period) apt() (total int, byPkg map[string]int) {
	byPkg = map[string]int{}
	for _, d := range p.days {
		for _, r := range d.Downloads {
			total += r.Apt
			byPkg[r.Package] += r.Apt
		}
	}
	return total, byPkg
}

// periods devuelve los últimos n días hasta el último recogido y, si se puede
// comparar, los n anteriores.
func (s *Store) periods(n int, now time.Time) (cur period, prev *period, err error) {
	start, ok, err := s.Start()
	if err != nil {
		return cur, nil, err
	}
	if !ok {
		return cur, nil, ErrNoHistory
	}
	to := lastDay(now)
	for ; ; to = to.AddDate(0, 0, -1) {
		if to.Before(start) {
			return cur, nil, ErrNoHistory
		}
		has, err := s.Has(to)
		if err != nil {
			return cur, nil, err
		}
		if has {
			break
		}
	}
	from := to.AddDate(0, 0, 1-n)
	if from.Before(start) {
		cur, err = s.period(start, to)
		return cur, nil, err
	}
	if cur, err = s.period(from, to); err != nil {
		return cur, nil, err
	}
	if pf := from.AddDate(0, 0, -n); !pf.Before(start) && cur.comparable() {
		p, err := s.period(pf, from.AddDate(0, 0, -1))
		if err != nil {
			return cur, nil, err
		}
		if p.comparable() {
			prev = &p
		}
	}
	return cur, prev, nil
}

// Report arma el informe de los últimos n días. st es el estado publicado.
func (s *Store) Report(n int, now time.Time, st *repo.State) (*Report, error) {
	cur, prev, err := s.periods(n, now)
	if err != nil {
		return nil, err
	}
	r := &Report{From: dayString(cur.from), To: dayString(cur.to), Days: len(cur.days) + len(cur.missing), Missing: cur.missing}
	byPkg := map[string]*PackageCount{}
	daily := map[string][]int{} // un valor por día con datos separados
	complete := 0
	for _, d := range cur.days {
		if d.Status == NoData {
			r.NoData = append(r.NoData, d.Day)
			continue
		}
		if d.Estimated {
			r.Estimated = append(r.Estimated, d.Day)
		}
		if !d.Filtered {
			r.Unfiltered = append(r.Unfiltered, d.Day)
		}
		r.Unknown += d.Unknown
		today := map[string]int{}
		for _, row := range d.Downloads {
			p := byPkg[row.Package]
			if p == nil {
				p = &PackageCount{Package: row.Package}
				byPkg[row.Package] = p
			}
			p.Apt += row.Apt
			p.Other += row.Other
			r.Total += row.Apt
			r.Other += row.Other
			today[row.Package] += row.Apt
		}
		complete++
		for pkg, c := range today {
			// Los días anteriores sin filas del paquete son ceros.
			for len(daily[pkg]) < complete-1 {
				daily[pkg] = append(daily[pkg], 0)
			}
			daily[pkg] = append(daily[pkg], c)
		}
	}
	for pkg, v := range daily {
		for len(v) < complete {
			v = append(v, 0)
		}
		daily[pkg] = v
	}
	var before map[string]int
	if prev != nil {
		total, m := prev.apt()
		r.Previous, before = &total, m
	}
	for _, p := range byPkg {
		if before != nil {
			v := before[p.Package]
			p.Previous = &v
		}
		r.Packages = append(r.Packages, *p)
	}
	slices.SortFunc(r.Packages, func(a, b PackageCount) int {
		return cmp.Or(cmp.Compare(b.Apt, a.Apt), cmp.Compare(b.Other, a.Other), strings.Compare(a.Package, b.Package))
	})
	for pkg := range st.Packages {
		if p := byPkg[pkg]; p == nil || p.Apt == 0 && len(r.Unfiltered) == 0 {
			r.Unused = append(r.Unused, pkg)
		}
	}
	slices.Sort(r.Unused)
	for _, d := range cur.days {
		perPkg := map[string]int{}
		for _, row := range d.Downloads {
			perPkg[row.Package] += row.Apt
		}
		for pkg, c := range perPkg {
			if c > 100 && c > 10*median(daily[pkg]) {
				r.Peaks = append(r.Peaks, Peak{Day: d.Day, Package: pkg, Apt: c})
			}
		}
	}
	slices.SortFunc(r.Peaks, func(a, b Peak) int {
		return cmp.Or(strings.Compare(a.Day, b.Day), strings.Compare(a.Package, b.Package))
	})
	return r, nil
}

func median(v []int) int {
	if len(v) == 0 {
		return 0
	}
	v = slices.Sorted(slices.Values(v))
	return v[len(v)/2]
}

// Detail arma el informe de un paquete.
func (s *Store) Detail(pkg string, n int, now time.Time, ix *Index) (*Detail, error) {
	cur, prev, err := s.periods(n, now)
	if err != nil {
		return nil, err
	}
	d := &Detail{Package: pkg, From: dayString(cur.from), To: dayString(cur.to)}
	rows := map[Artifact]Row{}
	for _, day := range cur.days {
		for _, r := range day.Downloads {
			if r.Package != pkg {
				continue
			}
			k := Artifact{r.Package, r.Version, r.Arch}
			t := rows[k]
			t.Package, t.Version, t.Arch = r.Package, r.Version, r.Arch
			t.Apt += r.Apt
			t.Other += r.Other
			rows[k] = t
			d.Total += r.Apt
			d.Other += r.Other
		}
	}
	for _, r := range rows {
		d.Versions = append(d.Versions, r)
	}
	slices.SortFunc(d.Versions, func(a, b Row) int {
		return cmp.Or(cmp.Compare(b.Apt, a.Apt), cmp.Compare(b.Other, a.Other), strings.Compare(a.Version, b.Version), strings.Compare(a.Arch, b.Arch))
	})
	if prev != nil {
		_, m := prev.apt()
		v := m[pkg]
		d.Previous = &v
	}
	for _, p := range ix.Publications {
		if p.Package == pkg && !p.Time.Before(cur.from) && p.Time.Before(cur.to.AddDate(0, 0, 1)) {
			d.Published = append(d.Published, p.Version)
		}
	}
	d.Notes = cur.notes()
	return d, nil
}

// notes son los avisos que acompañan a los totales (FR-016).
func (p period) notes() []string {
	var noData, estimated, unfiltered []string
	for _, d := range p.days {
		switch {
		case d.Status == NoData:
			noData = append(noData, d.Day)
			continue
		case !d.Filtered:
			unfiltered = append(unfiltered, d.Day)
		}
		if d.Estimated {
			estimated = append(estimated, d.Day)
		}
	}
	return notes(noData, p.missing, estimated, unfiltered)
}

func notes(noData, missing, estimated, unfiltered []string) []string {
	var out []string
	add := func(days []string, what string) {
		if n := len(days); n == 1 {
			out = append(out, fmt.Sprintf("1 día %s: %s", what, days[0]))
		} else if n > 1 {
			out = append(out, fmt.Sprintf("%d días %s (entre %s y %s)", n, what, days[0], days[n-1]))
		}
	}
	add(noData, "sin datos")
	add(missing, "sin recoger")
	add(estimated, "con totales estimados")
	add(unfiltered, "sin separar los clientes APT")
	return out
}

func change(now int, before *int) string {
	switch {
	case before == nil:
		return ""
	case *before == 0 && now == 0:
		return "="
	case *before == 0:
		return "nuevo"
	}
	return fmt.Sprintf("%+d %%", (now-*before)*100 / *before)
}

// WriteText escribe el informe para leerlo en la terminal.
func (r *Report) WriteText(w io.Writer) {
	fmt.Fprintf(w, "Descargas del %s al %s (%d días, UTC)\n\n", r.From, r.To, r.Days)
	fmt.Fprintf(w, "Con APT: %d", r.Total)
	if r.Previous != nil {
		fmt.Fprintf(w, " (periodo anterior: %d, %s)", *r.Previous, change(r.Total, r.Previous))
	}
	fmt.Fprintf(w, "\nOtros:   %d (navegadores, bots y pruebas propias)\n", r.Other)
	if r.Unknown > 0 {
		fmt.Fprintf(w, "Desconocidas: %d (rutas que no son de ningún .deb publicado)\n", r.Unknown)
	}
	if r.Previous == nil {
		fmt.Fprintln(w, "Sin comparación: falta historial completo del periodo anterior.")
	}
	for _, n := range notes(r.NoData, r.Missing, r.Estimated, r.Unfiltered) {
		fmt.Fprintf(w, "Aviso: %s.\n", n)
	}
	if len(r.Packages) > 0 {
		fmt.Fprintf(w, "\n%-24s %8s %8s  %s\n", "Paquete", "APT", "Otros", "Cambio")
		for _, p := range r.Packages {
			fmt.Fprintln(w, strings.TrimRight(fmt.Sprintf("%-24s %8d %8d  %s", p.Package, p.Apt, p.Other, change(p.Apt, p.Previous)), " "))
		}
	}
	if len(r.Unused) > 0 {
		fmt.Fprintf(w, "\nPublicados sin descargas con APT (%d): %s\n", len(r.Unused), strings.Join(r.Unused, " "))
	}
	for _, p := range r.Peaks {
		fmt.Fprintf(w, "Pico: %s, %d descargas de %s\n", p.Day, p.Apt, p.Package)
	}
	fmt.Fprintln(w, "\nSon descargas, no usuarios: cada equipo y cada actualización suman.")
}

// WriteText escribe el detalle de un paquete.
func (d *Detail) WriteText(w io.Writer) {
	fmt.Fprintf(w, "%s: descargas del %s al %s (UTC)\n\nCon APT: %d", d.Package, d.From, d.To, d.Total)
	if d.Previous != nil {
		fmt.Fprintf(w, " (periodo anterior: %d, %s)", *d.Previous, change(d.Total, d.Previous))
	}
	fmt.Fprintf(w, "\nOtros:   %d\nVersiones publicadas en el periodo: %d", d.Other, len(d.Published))
	if len(d.Published) > 0 {
		fmt.Fprintf(w, " (%s)", strings.Join(d.Published, ", "))
	}
	fmt.Fprintln(w)
	for _, n := range d.Notes {
		fmt.Fprintf(w, "Aviso: %s.\n", n)
	}
	if len(d.Versions) > 0 {
		fmt.Fprintf(w, "\n%-36s %-6s %8s %8s\n", "Versión", "Arq.", "APT", "Otros")
		for _, r := range d.Versions {
			fmt.Fprintf(w, "%-36s %-6s %8d %8d\n", r.Version, r.Arch, r.Apt, r.Other)
		}
	}
}
