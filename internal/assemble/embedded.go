package assemble

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// EmbeddedVersions devuelve las versiones de una biblioteca embebida que el
// patrón (un grupo de captura) encuentra en el archivo dst del paquete, sin
// repetir y ordenadas (constitución VII, 1.16.0).
func EmbeddedVersions(files []File, dst string, re *regexp.Regexp) ([]string, error) {
	i := slices.IndexFunc(files, func(f File) bool { return f.Dst == dst })
	if i < 0 {
		return nil, fmt.Errorf("%s no está en el paquete", dst)
	}
	data, err := os.ReadFile(files[i].Src)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range re.FindAllSubmatch(data, -1) {
		if v := string(m[1]); !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out, nil
}

// CheckEmbedded exige que el archivo dst lleve exactamente la versión
// declarada de la biblioteca: si el patrón no la encuentra, o encuentra otra,
// la versión falla (la declaración del manifiesto ya no es cierta).
func CheckEmbedded(files []File, library, version, dst string, re *regexp.Regexp) error {
	got, err := EmbeddedVersions(files, dst, re)
	if err != nil {
		return fmt.Errorf("embedded_libraries %s: %v", library, err)
	}
	switch {
	case len(got) == 0:
		return fmt.Errorf("embedded_libraries: no se encontró %s en %s; si ya no la embebe, quita la declaración", library, dst)
	case len(got) != 1 || got[0] != version:
		return fmt.Errorf("embedded_libraries: %s declara %s %s, pero el binario trae %s", dst, library, version, strings.Join(got, ", "))
	}
	return nil
}
