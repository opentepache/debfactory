package stats

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Store es el historial en <data>/stats: un archivo por día. Que el archivo
// exista significa que el día está recogido, así que un día está completo o no
// está (FR-005).
type Store struct{ Dir string }

// NewStore es el historial de un directorio de datos.
func NewStore(dataDir string) *Store { return &Store{Dir: filepath.Join(dataDir, "stats")} }

func (s *Store) daysDir() string           { return filepath.Join(s.Dir, "days") }
func (s *Store) metaPath() string          { return filepath.Join(s.Dir, "meta.json") }
func (s *Store) dayPath(day string) string { return filepath.Join(s.daysDir(), day+".json") }

// fixPath es la corrección de un día: lo reemplaza al leer, sin tocar el
// archivo original ni su copia.
func (s *Store) fixPath(day string) string { return filepath.Join(s.daysDir(), day+".fix.json") }

type meta struct {
	Schema int    `json:"schema"`
	Start  string `json:"start"`
}

// Start es el primer día del historial: el más antiguo que el hosting
// conservaba en la primera recogida. ok es false si nunca se recogió.
func (s *Store) Start() (start time.Time, ok bool, err error) {
	var m meta
	err = readJSON(s.metaPath(), &m)
	if errors.Is(err, os.ErrNotExist) {
		return time.Time{}, false, nil
	}
	if err == nil && m.Schema != Schema {
		err = fmt.Errorf("schema %d; se admite %d", m.Schema, Schema)
	}
	if err == nil {
		start, err = parseDay(m.Start)
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("stats: %s: %w", s.metaPath(), err)
	}
	return start, true, nil
}

// SetStart guarda el primer día.
func (s *Store) SetStart(t time.Time) error {
	return writeJSON(s.metaPath(), meta{Schema: Schema, Start: dayString(t)})
}

// Has indica si el día está recogido.
func (s *Store) Has(day time.Time) (bool, error) {
	_, err := os.Stat(s.dayPath(dayString(day)))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Read lee un día; ok es false si no está recogido.
func (s *Store) Read(day time.Time) (d Day, ok bool, err error) {
	path := s.fixPath(dayString(day))
	if err = readJSON(path, &d); errors.Is(err, os.ErrNotExist) {
		path = s.dayPath(dayString(day))
		err = readJSON(path, &d)
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return Day{}, false, nil
	case err == nil && d.Schema != Schema:
		err = fmt.Errorf("schema %d; se admite %d", d.Schema, Schema)
	case err == nil && d.Day != dayString(day):
		err = fmt.Errorf("dice ser del día %s", d.Day)
	case err == nil && d.Status != Complete && d.Status != NoData:
		err = fmt.Errorf("status %q desconocido", d.Status)
	}
	if err != nil {
		return Day{}, false, fmt.Errorf("stats: %s: %w", path, err)
	}
	return d, true, nil
}

// Write guarda un día que no estaba recogido. Un día guardado es final.
func (s *Store) Write(d Day) error {
	t, err := parseDay(d.Day)
	if err != nil {
		return fmt.Errorf("stats: %w", err)
	}
	if has, err := s.Has(t); err != nil {
		return err
	} else if has {
		return fmt.Errorf("stats: el día %s ya está recogido", d.Day)
	}
	return write(s.dayPath(d.Day), d)
}

// WriteFix guarda la corrección de un día ya recogido.
func (s *Store) WriteFix(d Day) error { return write(s.fixPath(d.Day), d) }

func write(path string, d Day) error {
	d.Schema = Schema
	d.Downloads = slices.DeleteFunc(slices.Clone(d.Downloads), func(r Row) bool { return r.Apt == 0 && r.Other == 0 })
	slices.SortFunc(d.Downloads, func(a, b Row) int {
		return cmp.Or(strings.Compare(a.Package, b.Package), strings.Compare(a.Version, b.Version), strings.Compare(a.Arch, b.Arch))
	})
	if d.Downloads == nil {
		d.Downloads = []Row{}
	}
	return writeJSON(path, d)
}

// Lock impide dos recogidas a la vez.
func (s *Store) Lock() (func(), error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("stats: hay otra recogida en curso")
	}
	return func() { f.Close() }, nil
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// writeJSON escribe con un temporal, fsync y rename: nunca queda a medias.
func writeJSON(path string, v any) (err error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("stats: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("stats: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return fmt.Errorf("stats: %w", err)
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
			err = fmt.Errorf("stats: %w", err)
		}
	}()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := errors.Join(f.Chmod(0o644), f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
