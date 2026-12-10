package ci

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"go.yaml.in/yaml/v3"

	"debfactory/internal/config"
)

// policyKeys son las claves de config/debfactory.yaml que entran en un .deb o
// en un gate y que la validación de manifiestos no compara con lo publicado
// (specs/012, research D4, data-model §2), en el orden del informe.
var policyKeys = []string{"lintian", "elf_dependencies", "maintainer", "completions_image", "level2"}

// ContentPolicy devuelve las claves de política de contenido que cambiaron
// entre base y el checkout de root ("licenses" para config/licenses.yaml y
// las de policyKeys), para el aviso que recomienda rebuild-all (specs/012,
// FR-010a). changed es la lista completa de archivos cambiados, no la
// filtrada por ci.code_paths. Compara YAML decodificado: comentarios, orden
// y formato no cuentan. Un archivo ausente en un lado, ilegible o inválido
// cuenta como cambio (el aviso es conservador; nunca reconstruye).
func ContentPolicy(ctx context.Context, root, base string, changed []string) []string {
	var out []string
	if slices.Contains(changed, config.LicensesFile) {
		old, errOld := yamlAt(ctx, root, base, config.LicensesFile)
		cur, errCur := yamlFile(root, config.LicensesFile)
		if errOld != nil || errCur != nil || !reflect.DeepEqual(old, cur) {
			out = append(out, "licenses")
		}
	}
	if slices.Contains(changed, config.MainFile) {
		old, errOld := yamlAt(ctx, root, base, config.MainFile)
		cur, errCur := yamlFile(root, config.MainFile)
		for _, k := range policyKeys {
			if errOld != nil || errCur != nil || !reflect.DeepEqual(old[k], cur[k]) {
				out = append(out, k)
			}
		}
	}
	return out
}

// yamlAt lee un archivo YAML de root en la revisión rev.
func yamlAt(ctx context.Context, root, rev, file string) (map[string]any, error) {
	b, err := gitOut(ctx, root, "show", rev+":"+file)
	if err != nil {
		return nil, err
	}
	return decodeYAMLMap([]byte(b))
}

// yamlFile lee un archivo YAML del checkout de root.
func yamlFile(root, file string) (map[string]any, error) {
	b, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		return nil, err
	}
	return decodeYAMLMap(b)
}

func decodeYAMLMap(b []byte) (map[string]any, error) {
	var m map[string]any
	if err := yaml.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}
