package site

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// ModelFile es el nombre del archivo de datos del sitio: el que exporta
// debfactory en <data>/site y el que opentepache-site publica en la raíz.
const ModelFile = "site.json"

// DataPath es el archivo de datos del sitio en <data> (specs/011-site-app,
// contracts/site-data.md): la única entrada de opentepache-site.
func DataPath(dataDir string) string {
	return filepath.Join(dataDir, "site", ModelFile)
}

// Export escribe m en path (DataPath en el flujo) de forma atómica: un
// temporal en el mismo directorio, fsync y rename (specs/011, data-model §1).
// Nunca deja un archivo a medias. Quien escribe DataPath MUST tener tomado
// <data>/lock.
func Export(m *Model, path string) error { return writeJSON(m, path) }

// WriteDistro escribe distro.json en path, de forma atómica.
func WriteDistro(d *DistroData, path string) error { return writeJSON(d, path) }

func writeJSON(v any, path string) (err error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return siteErr("%v", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return siteErr("%v", err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return siteErr("%v", err)
	}
	defer func() {
		if err != nil {
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return siteErr("%v", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return siteErr("%v", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return siteErr("%v", err)
	}
	if err := tmp.Close(); err != nil {
		return siteErr("%v", err)
	}
	if err := renameFile(tmp.Name(), path); err != nil {
		return siteErr("%v", err)
	}
	return nil
}

// renameFile es os.Rename; las pruebas lo reemplazan para simular un fallo.
var renameFile = os.Rename
