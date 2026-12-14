package supply

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"debfactory/internal/cargolock"
	"debfactory/internal/manifest"
)

// Prebuilt es un archivo binario precompilado en un árbol de fuente
// (specs/014, research D9).
type Prebuilt struct {
	Path string // relativa a la raíz, con /
	Kind string // ELF, PE, Mach-O, ar, wasm o "extensión .<ext>"
}

// prebuiltExts son las extensiones de objetos, bibliotecas y ejecutables.
var prebuiltExts = []string{".o", ".obj", ".a", ".lib", ".so", ".dll", ".dylib", ".exe", ".wasm"}

// FindPrebuilt recorre root y devuelve, ordenados, los archivos que son
// binarios por su firma (ELF, PE, Mach-O, ar, wasm) o por su extensión (si
// no son texto).
// No sigue enlaces simbólicos.
func FindPrebuilt(root string) ([]Prebuilt, error) {
	var out []Prebuilt
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		kind, err := prebuiltKind(p)
		if err != nil {
			return err
		}
		if kind != "" {
			out = append(out, Prebuilt{Path: filepath.ToSlash(rel), Kind: kind})
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, err
}

func prebuiltKind(p string) (string, error) {
	fh, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(fh, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "", err
	}
	head = head[:n]
	switch {
	case bytes.HasPrefix(head, []byte("\x7fELF")):
		return "ELF", nil
	case bytes.HasPrefix(head, []byte("!<arch>\n")):
		return "ar", nil
	case bytes.HasPrefix(head, []byte("\x00asm")):
		return "wasm", nil
	case isPE(head):
		return "PE", nil
	case len(head) >= 4:
		switch binary.BigEndian.Uint32(head) {
		case 0xfeedface, 0xfeedfacf, 0xcefaedfe, 0xcffaedfe, 0xcafebabe:
			return "Mach-O", nil
		}
	}
	// Por extensión, solo si no es texto: un objeto (COFF, por ejemplo) o una
	// biblioteca tiene bytes nulos en su cabecera; un texto como
	// COPYING.LIB (la LGPL) no.
	if !bytes.Contains(head, []byte{0}) {
		return "", nil
	}
	ext := strings.ToLower(filepath.Ext(p))
	for _, e := range prebuiltExts {
		if ext == e {
			return "extensión " + e, nil
		}
	}
	return "", nil
}

// isPE: cabecera MZ que apunta a una firma PE\0\0.
func isPE(head []byte) bool {
	if len(head) < 0x40 || !bytes.HasPrefix(head, []byte("MZ")) {
		return false
	}
	off := int(binary.LittleEndian.Uint32(head[0x3c:]))
	return off+4 <= len(head) && bytes.Equal(head[off:off+4], []byte("PE\x00\x00"))
}

// ApplyRemove borra de vendor las rutas de deps.remove (<directorio del
// crate>/<ruta>; un directorio si termina en /) y las quita de files en el
// .cargo-checksum.json de su crate, para que cargo no las eche en falta.
// Devuelve cuántos archivos borró. Una ruta que no existe (o que cae en un
// crate fuera del cierre) es un error.
func ApplyRemove(vendor string, remove []manifest.PathReason) (int, error) {
	n := 0
	for i, r := range remove {
		crate, rest, _ := strings.Cut(strings.TrimSuffix(r.Path, "/"), "/")
		p := filepath.Join(vendor, filepath.FromSlash(strings.TrimSuffix(r.Path, "/")))
		st, err := os.Lstat(p)
		if err != nil || (strings.HasSuffix(r.Path, "/") != st.IsDir()) {
			return n, fmt.Errorf("deps.remove[%d]: %s no está en el cierre", i, r.Path)
		}
		sumPath := filepath.Join(vendor, crate, ".cargo-checksum.json")
		sum, err := cargolock.ReadChecksum(sumPath)
		if err != nil {
			return n, err
		}
		if st.IsDir() {
			err = filepath.WalkDir(p, func(q string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					n++
				}
				return err
			})
			if err != nil {
				return n, err
			}
		} else {
			n++
		}
		if err := os.RemoveAll(p); err != nil {
			return n, err
		}
		for f := range sum.Files {
			if f == rest || st.IsDir() && strings.HasPrefix(f, rest+"/") {
				delete(sum.Files, f)
			}
		}
		if err := cargolock.WriteChecksum(sumPath, sum); err != nil {
			return n, err
		}
	}
	return n, nil
}

// covered indica si rel cae en alguna de las rutas (archivo exacto o
// directorio con / final) y en cuál.
func covered(rel string, paths []manifest.PathReason) (int, bool) {
	for i, x := range paths {
		if rel == x.Path || strings.HasSuffix(x.Path, "/") && strings.HasPrefix(rel, x.Path) {
			return i, true
		}
	}
	return -1, false
}
