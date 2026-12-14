package build

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// applyPatches aplica al fuente extraído en src los parches de
// debian/patches/series del paquete, en orden, antes de resolver sus
// dependencias. Así lock, el vendor y la revisión de la configuración de
// cargo (specs/014, research D3) ven el mismo árbol que compila
// dpkg-buildpackage, que también los aplica al desempaquetar el .dsc. Sin
// series no hay nada que aplicar.
//
// Usa git apply: exige el contexto exacto (como dpkg-source, sin fuzz),
// rechaza rutas que salgan del árbol y git está en el runner. Cada línea de
// series es "<parche> [-pN]"; # empieza un comentario.
func applyPatches(ctx context.Context, debianDir, src string) ([]string, error) {
	dir := filepath.Join(debianDir, "patches")
	data, err := os.ReadFile(filepath.Join(dir, "series"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var applied []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line, _, _ := strings.Cut(sc.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		name, strip := f[0], "-p1"
		switch {
		case len(f) == 2 && len(f[1]) == 3 && strings.HasPrefix(f[1], "-p") && f[1][2] >= '0' && f[1][2] <= '9':
			strip = f[1]
		case len(f) > 1:
			return applied, fmt.Errorf("debian/patches/series:%d: opción no admitida %q (solo -pN)", n, strings.Join(f[1:], " "))
		}
		if !filepath.IsLocal(name) {
			return applied, fmt.Errorf("debian/patches/series:%d: ruta inválida %s", n, name)
		}
		patch := filepath.Join(dir, name)
		cmd := exec.CommandContext(ctx, "git", "apply", strip, "--whitespace=nowarn", patch)
		cmd.Dir = src
		// Que git no busque un repositorio de más arriba (p. ej. el clon de
		// packages): src se trata como un árbol suelto.
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(src), "LC_ALL=C")
		if out, err := cmd.CombinedOutput(); err != nil {
			return applied, fmt.Errorf("debian/patches/%s no se aplica al fuente: %s", name, strings.TrimSpace(string(out)))
		}
		applied = append(applied, name)
	}
	return applied, sc.Err()
}
