package stats

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// settle es lo que se espera tras terminar un día, para que el hosting ya
	// tenga todas sus peticiones (research D3).
	settle = 6 * time.Hour
	// minInterval es el intervalo más corto en que se parte una respuesta
	// truncada.
	minInterval = time.Minute
)

// Result resume una recogida.
type Result struct {
	Collected, NoData, Pending int
	Fixed                      int // días ya guardados que se corrigieron
}

// Collector recoge los días pendientes.
type Collector struct {
	Source Source
	Store  *Store
	Index  *Index
	Now    time.Time
	Log    func(string)
}

// lastDay es el último día terminado hace settle o más.
func lastDay(now time.Time) time.Time { return date(now.Add(-settle)).AddDate(0, 0, -1) }

// Collect recoge los días pendientes, del más antiguo al más nuevo. Un día que
// falla queda pendiente y se sigue con los demás; el error los reúne.
func (c *Collector) Collect(ctx context.Context) (Result, error) {
	var res Result
	release, err := c.Store.Lock()
	if err != nil {
		return res, err
	}
	defer release()
	lim, err := c.Source.Limits(ctx)
	if err != nil {
		return res, err
	}
	// El primer día que el hosting conserva entero.
	oldest := date(c.Now.Add(-lim.Retention)).AddDate(0, 0, 1)
	start, ok, err := c.Store.Start()
	if err != nil {
		return res, err
	}
	if !ok {
		start = oldest
		if err := c.Store.SetStart(start); err != nil {
			return res, err
		}
	}
	var errs []error
	for day := start; !day.After(lastDay(c.Now)); day = day.AddDate(0, 0, 1) {
		has, err := c.Store.Has(day)
		if err != nil {
			return res, err
		}
		if has {
			if day.Before(oldest) {
				continue
			}
			fixed, err := c.fix(ctx, lim, day)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: corrección: %w", dayString(day), err))
			} else if fixed {
				res.Fixed++
			}
			continue
		}
		if err := ctx.Err(); err != nil {
			return res, errors.Join(append(errs, err)...)
		}
		name := dayString(day)
		d := Day{Day: name, Status: NoData, CollectedAt: c.Now.UTC().Truncate(time.Second)}
		if !day.Before(oldest) {
			if d, err = c.collectDay(ctx, lim, day); err != nil {
				res.Pending++
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
				continue
			}
		}
		if err := c.Store.Write(d); err != nil {
			return res, errors.Join(append(errs, err)...)
		}
		if d.Status == NoData {
			res.NoData++
			c.Log(fmt.Sprintf("stats: %s: sin datos: el hosting ya no los conserva", name))
			continue
		}
		res.Collected++
		apt, other := d.Totals()
		line := fmt.Sprintf("stats: %s: %d descargas con APT, %d de otros, %d desconocidas", name, apt, other, d.Unknown)
		if !d.Filtered {
			line = fmt.Sprintf("stats: %s: %d descargas sin filtrar, %d desconocidas", name, other, d.Unknown)
		}
		if d.Estimated {
			line += " (estimado)"
		}
		c.Log(line)
	}
	return res, errors.Join(errs...)
}

// fix corrige un día guardado con las reglas de atribución anteriores, si tiene
// descargas desconocidas y el hosting todavía lo conserva. Solo agrega los .deb
// que faltaban: lo ya contado no cambia, aunque el muestreo dé ahora otra
// cifra, así que un total nunca baja ni suma dos veces.
func (c *Collector) fix(ctx context.Context, lim Limits, day time.Time) (bool, error) {
	old, _, err := c.Store.Read(day)
	if err != nil || old.Status != Complete || old.Unknown == 0 || old.Attribution >= Attribution {
		return false, err
	}
	// Se pide como entonces, con lo de APT aparte o sin separar.
	if old.Filtered && !lim.CanFilter {
		return false, nil
	}
	lim.CanFilter = old.Filtered
	d, err := c.collectDay(ctx, lim, day)
	if err != nil {
		return false, err
	}
	known := map[Artifact]bool{}
	for _, r := range old.Downloads {
		known[Artifact{r.Package, r.Version, r.Arch}] = true
	}
	apt, other := 0, 0
	for _, r := range d.Downloads {
		if !known[Artifact{r.Package, r.Version, r.Arch}] {
			old.Downloads = append(old.Downloads, r)
			apt += r.Apt
			other += r.Other
		}
	}
	old.Unknown = max(old.Unknown-apt-other, 0)
	old.Estimated = old.Estimated || d.Estimated
	old.CollectedAt, old.Attribution = d.CollectedAt, Attribution
	if err := c.Store.WriteFix(old); err != nil {
		return false, err
	}
	c.Log(fmt.Sprintf("stats: %s: corregido: %d descargas con APT y %d de otros eran desconocidas; quedan %d", old.Day, apt, other, old.Unknown))
	return true, nil
}

func (c *Collector) collectDay(ctx context.Context, lim Limits, day time.Time) (Day, error) {
	d := Day{Day: dayString(day), Status: Complete, Filtered: lim.CanFilter, Attribution: Attribution, CollectedAt: c.Now.UTC().Truncate(time.Second)}
	end := day.AddDate(0, 0, 1)
	all, err := c.paths(ctx, lim, day, end, false)
	if err != nil {
		return d, err
	}
	apt := Counts{ByPath: map[string]int{}}
	if lim.CanFilter {
		if apt, err = c.paths(ctx, lim, day, end, true); err != nil {
			return d, err
		}
	}
	d.Estimated = all.Estimated || apt.Estimated
	// Con muestreo, una ruta puede salir solo en una de las dos consultas.
	paths := map[string]bool{}
	for p := range all.ByPath {
		paths[p] = true
	}
	for p := range apt.ByPath {
		paths[p] = true
	}
	rows := map[Artifact]Row{}
	for p := range paths {
		n, other := apt.ByPath[p], max(all.ByPath[p]-apt.ByPath[p], 0)
		a, ok := c.Index.Lookup(p)
		if !ok {
			d.Unknown += n + other
			continue
		}
		r := rows[a]
		r.Package, r.Version, r.Arch = a.Package, a.Version, a.Arch
		r.Apt += n
		r.Other += other
		rows[a] = r
	}
	for _, r := range rows {
		d.Downloads = append(d.Downloads, r)
	}
	return d, nil
}

// paths pide [from, to) y lo parte en dos si es más largo de lo que admite el
// hosting o si la respuesta llegó truncada: nunca se guarda una incompleta.
func (c *Collector) paths(ctx context.Context, lim Limits, from, to time.Time, onlyAPT bool) (Counts, error) {
	if to.Sub(from) <= lim.MaxDuration {
		n, err := c.Source.Paths(ctx, from, to, onlyAPT)
		if err != nil || !n.Truncated {
			return n, err
		}
	}
	if to.Sub(from) < 2*minInterval {
		return Counts{}, fmt.Errorf("la respuesta de %s sigue incompleta en el intervalo más corto", from.Format(time.RFC3339))
	}
	mid := from.Add(to.Sub(from) / 2).Truncate(time.Second)
	a, err := c.paths(ctx, lim, from, mid, onlyAPT)
	if err != nil {
		return Counts{}, err
	}
	b, err := c.paths(ctx, lim, mid, to, onlyAPT)
	if err != nil {
		return Counts{}, err
	}
	for p, n := range b.ByPath {
		a.ByPath[p] += n
	}
	a.Estimated = a.Estimated || b.Estimated
	return a, nil
}

// Behind dice desde qué día falta recoger y cuántos faltan. Con n = 0 está al
// día o nunca se activó.
func (s *Store) Behind(now time.Time) (since time.Time, n int, err error) {
	start, ok, err := s.Start()
	if err != nil || !ok {
		return time.Time{}, 0, err
	}
	for day := start; !day.After(lastDay(now)); day = day.AddDate(0, 0, 1) {
		has, err := s.Has(day)
		if err != nil {
			return time.Time{}, 0, err
		}
		if has {
			continue
		}
		if n++; n == 1 {
			since = day
		}
	}
	return since, n, nil
}
