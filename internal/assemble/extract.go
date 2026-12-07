// Package assemble prepara el árbol del paquete: extrae el artefacto, resuelve
// install[], man pages y completions, y calcula Depends desde ELF.
package assemble

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ulikunitz/xz"
)

// maxMember limita lo que se lee de un solo miembro con ExtractFile.
const maxMember = 16 << 20

// Extract extrae el artefacto (zip, tar.gz, tar.xz o binary) en dir. Un binario suelto
// se copia como dir/<name>. Rechaza rutas absolutas, ".." y enlaces que salgan
// de dir; conserva el bit ejecutable de origen.
func Extract(archive, format, dir, name string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	switch format {
	case "binary":
		return copyFile(archive, filepath.Join(dir, name), 0o755)
	case "zip":
		return extractZip(archive, dir)
	case "tar.gz", "tar.xz":
		return extractTar(archive, format, dir)
	}
	return fmt.Errorf("formato desconocido %q", format)
}

// ExtractFile devuelve el contenido de un único miembro regular del artefacto.
func ExtractFile(archive, format, member string) ([]byte, error) {
	want := path.Clean(member)
	switch format {
	case "zip":
		zr, err := zip.OpenReader(archive)
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		for _, f := range zr.File {
			if path.Clean(f.Name) == want && f.Mode().IsRegular() {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return readLimited(rc)
			}
		}
	case "tar.gz", "tar.xz":
		var found []byte
		err := walkTar(archive, format, func(h *tar.Header, r io.Reader) error {
			if found == nil && path.Clean(h.Name) == want && h.Typeflag == tar.TypeReg {
				b, err := readLimited(r)
				found = b
				return err
			}
			return nil
		})
		if err != nil || found != nil {
			return found, err
		}
	default:
		return nil, fmt.Errorf("un artefacto %q no tiene archivos internos", format)
	}
	return nil, fmt.Errorf("no existe %q en el artefacto", member)
}

func readLimited(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxMember+1))
	if err == nil && len(b) > maxMember {
		err = errors.New("miembro demasiado grande")
	}
	return b, err
}

// entryName limpia el nombre de una entrada y exige que sea relativa y no
// salga del directorio de extracción ("." es la raíz misma).
func entryName(name string) (string, error) {
	clean := path.Clean(strings.TrimPrefix(name, "./"))
	if path.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("entrada con ruta insegura %q", name)
	}
	return clean, nil
}

// checkLink exige que el destino de un enlace quede dentro de dir, contando
// desde el lugar del enlace (sin enlaces intermedios: ver extractor.place).
func checkLink(name, target string) error {
	if path.IsAbs(target) {
		return fmt.Errorf("enlace %q apunta fuera del artefacto (%q)", name, target)
	}
	resolved := path.Join(path.Dir(path.Clean(name)), target)
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf("enlace %q apunta fuera del artefacto (%q)", name, target)
	}
	return nil
}

func modeFor(m os.FileMode) os.FileMode {
	if m&0o111 != 0 {
		return 0o755
	}
	return 0o644
}

// extractor escribe las entradas de un artefacto dentro de un os.Root: ninguna
// operación sigue un enlace que salga del directorio. Además rechaza toda
// entrada cuya ruta pase por un enlace ya extraído, para que la comprobación
// léxica de checkLink corresponda a la ubicación real del enlace. Sin esto,
// un enlace "d" -> "." más "d/d/l" -> "../../x" dejaba escribir fuera de dir.
type extractor struct {
	root *os.Root
}

// place valida name, comprueba que ningún directorio padre sea un enlace,
// crea los padres y quita lo que hubiera en name. Devuelve el nombre limpio.
func (x *extractor) place(name string) (string, error) {
	clean, err := entryName(name)
	if err != nil {
		return "", err
	}
	if clean == "." {
		return "", fmt.Errorf("entrada con ruta insegura %q", name)
	}
	if err := x.noLinkInParents(name, clean); err != nil {
		return "", err
	}
	if dir := path.Dir(clean); dir != "." {
		if err := x.root.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if fi, err := x.root.Lstat(clean); err == nil && !fi.IsDir() {
		if err := x.root.Remove(clean); err != nil {
			return "", err
		}
	}
	return clean, nil
}

func (x *extractor) noLinkInParents(name, clean string) error {
	parts := strings.Split(clean, "/")
	for i := 1; i < len(parts); i++ {
		fi, err := x.root.Lstat(strings.Join(parts[:i], "/"))
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("entrada %q pasa por el enlace %q", name, strings.Join(parts[:i], "/"))
		}
	}
	return nil
}

func (x *extractor) dir(name string) error {
	clean, err := entryName(name)
	if err != nil {
		return err
	}
	if clean == "." {
		return nil
	}
	if err := x.noLinkInParents(name, clean+"/x"); err != nil {
		return err
	}
	return x.root.MkdirAll(clean, 0o755)
}

func (x *extractor) file(name string, r io.Reader, mode os.FileMode) error {
	clean, err := x.place(name)
	if err != nil {
		return err
	}
	// O_EXCL: place quitó lo que hubiera; nunca escribir a través de un enlace.
	fh, err := x.root.OpenFile(clean, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(fh, r); err != nil {
		fh.Close()
		return err
	}
	if err := fh.Chmod(mode); err != nil {
		fh.Close()
		return err
	}
	return fh.Close()
}

func (x *extractor) symlink(name, target string) error {
	if err := checkLink(name, target); err != nil {
		return err
	}
	clean, err := x.place(name)
	if err != nil {
		return err
	}
	return x.root.Symlink(target, clean)
}

func (x *extractor) hardlink(name, target string) error {
	src, err := entryName(target)
	if err != nil {
		return err
	}
	if err := x.noLinkInParents(target, src); err != nil {
		return err
	}
	clean, err := x.place(name)
	if err != nil {
		return err
	}
	return x.root.Link(src, clean)
}

// checkLinks resuelve cada enlace extraído dentro del os.Root: un destino que
// pase por otro enlace y salga de dir es un error. Un enlace roto se acepta
// (checkLink ya validó su destino léxico).
func (x *extractor) checkLinks() error {
	return fs.WalkDir(x.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		if _, err := x.root.Stat(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("enlace %q apunta fuera del artefacto: %v", p, err)
		}
		return nil
	})
}

func extractInRoot(dir string, fn func(*extractor) error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	x := &extractor{root: root}
	if err := fn(x); err != nil {
		return err
	}
	return x.checkLinks()
}

func extractZip(archive, dir string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	return extractInRoot(dir, func(x *extractor) error {
		for _, f := range zr.File {
			if err := zipEntry(x, f); err != nil {
				return err
			}
		}
		return nil
	})
}

func zipEntry(x *extractor, f *zip.File) error {
	mode := f.Mode()
	switch {
	case mode.IsDir():
		return x.dir(f.Name)
	case mode&os.ModeSymlink != 0:
		rc, err := f.Open()
		if err != nil {
			return err
		}
		target, err := readLimited(rc)
		rc.Close()
		if err != nil {
			return err
		}
		return x.symlink(f.Name, string(target))
	case mode.IsRegular():
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		return x.file(f.Name, rc, modeFor(mode))
	}
	return fmt.Errorf("tipo de entrada no soportado en %q", f.Name)
}

// walkTar recorre un tar.gz o un tar.xz (xz en Go puro, sin el binario del
// sistema) y llama a fn con cada entrada.
func walkTar(archive, format string, fn func(*tar.Header, io.Reader) error) error {
	fh, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer fh.Close()
	var r io.Reader
	switch format {
	case "tar.gz":
		gz, err := gzip.NewReader(fh)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	case "tar.xz":
		xr, err := xz.NewReader(fh)
		if err != nil {
			return err
		}
		r = xr
	default:
		return fmt.Errorf("formato desconocido %q", format)
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := fn(h, tr); err != nil {
			return err
		}
	}
}

func extractTar(archive, format, dir string) error {
	return extractInRoot(dir, func(x *extractor) error {
		return walkTar(archive, format, func(h *tar.Header, r io.Reader) error {
			switch h.Typeflag {
			case tar.TypeXGlobalHeader:
				return nil
			case tar.TypeDir:
				return x.dir(h.Name)
			case tar.TypeReg:
				return x.file(h.Name, r, modeFor(os.FileMode(h.Mode)))
			case tar.TypeSymlink:
				return x.symlink(h.Name, h.Linkname)
			case tar.TypeLink:
				return x.hardlink(h.Name, h.Linkname)
			}
			return fmt.Errorf("tipo de entrada no soportado en %q", h.Name)
		})
	})
}

func writeFile(dst string, r io.Reader, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// O_NOFOLLOW: nunca escribir a través de un enlace creado por el artefacto.
	os.Remove(dst)
	fh, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(fh, r); err != nil {
		fh.Close()
		return err
	}
	if err := fh.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

func copyFile(src, dst string, mode os.FileMode) error {
	fh, err := os.Open(src)
	if err != nil {
		return err
	}
	defer fh.Close()
	return writeFile(dst, fh, mode)
}
