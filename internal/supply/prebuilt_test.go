package supply

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/cargolock"
	"debfactory/internal/manifest"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestFindPrebuilt (specs/014, research D9): binarios por firma y por
// extensión (con bytes nulos); el código y el texto no, aunque se llamen
// .lib (COPYING.LIB, la LGPL de wayland-protocols-plasma).
func TestFindPrebuilt(t *testing.T) {
	pe := make([]byte, 0x80)
	copy(pe, "MZ")
	binary.LittleEndian.PutUint32(pe[0x3c:], 0x40)
	copy(pe[0x40:], "PE\x00\x00")
	macho := []byte{0xcf, 0xfa, 0xed, 0xfe, 0, 0, 0, 0}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"bin/tool":       "\x7fELF\x02\x01",
		"lib/x.dll":      string(pe),
		"lib/macho":      string(macho),
		"lib/libz.a":     "!<arch>\nfoo",
		"assets/p.wasm":  "\x00asm\x01\x00\x00\x00",
		"obj/a.obj":      "\x64\x86\x02\x00coff",
		"obj/b.lib":      "x\x00",
		"COPYING.LIB":    "GNU LIBRARY GENERAL PUBLIC LICENSE\n",
		"obj/c.o":        "texto cualquiera",
		"src/lib.rs":     "fn main() {}\n",
		"data/table.blb": "texto\n",
		"README.md":      "MZ no es un PE\n",
	})
	got, err := FindPrebuilt(root)
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, p := range got {
		s = append(s, p.Path+"="+p.Kind)
	}
	want := "assets/p.wasm=wasm bin/tool=ELF lib/libz.a=ar lib/macho=Mach-O lib/x.dll=PE obj/a.obj=extensión .obj obj/b.lib=extensión .lib"
	if strings.Join(s, " ") != want {
		t.Errorf("FindPrebuilt:\n%s\nse esperaba:\n%s", strings.Join(s, " "), want)
	}
}

// TestApplyRemove: borra un archivo y un directorio y los quita del
// .cargo-checksum.json; una ruta que no existe falla.
func TestApplyRemove(t *testing.T) {
	vendor := t.TempDir()
	writeFiles(t, vendor, map[string]string{
		"libloading/src/lib.rs":           "//",
		"libloading/tests/a.dll":          "x",
		"libloading/tests/b/c.dll":        "x",
		"aws-lc-sys/prebuilt/x.obj":       "x",
		"aws-lc-sys/src/lib.rs":           "//",
		"libloading/.cargo-checksum.json": `{"files":{"src/lib.rs":"1","tests/a.dll":"2","tests/b/c.dll":"3"},"package":"p"}`,
		"aws-lc-sys/.cargo-checksum.json": `{"files":{"src/lib.rs":"1","prebuilt/x.obj":"2"},"package":"q"}`,
	})
	n, err := ApplyRemove(vendor, []manifest.PathReason{
		{Path: "libloading/tests/", Reason: "test fixtures"}, {Path: "aws-lc-sys/prebuilt/x.obj", Reason: "windows objects"}})
	if err != nil || n != 3 {
		t.Fatalf("n = %d, %v", n, err)
	}
	for _, p := range []string{"libloading/tests", "aws-lc-sys/prebuilt/x.obj"} {
		if _, err := os.Stat(filepath.Join(vendor, p)); err == nil {
			t.Errorf("%s sigue ahí", p)
		}
	}
	c, _ := cargolock.ReadChecksum(filepath.Join(vendor, "libloading/.cargo-checksum.json"))
	if len(c.Files) != 1 || c.Files["src/lib.rs"] != "1" {
		t.Errorf("checksum: %+v", c.Files)
	}
	c, _ = cargolock.ReadChecksum(filepath.Join(vendor, "aws-lc-sys/.cargo-checksum.json"))
	if len(c.Files) != 1 {
		t.Errorf("checksum: %+v", c.Files)
	}
	for _, bad := range []string{"libloading/nada", "otro/x", "aws-lc-sys/src"} {
		_, err := ApplyRemove(vendor, []manifest.PathReason{{Path: bad, Reason: "no existe aquí"}})
		if err == nil || !strings.Contains(err.Error(), "deps.remove[0]: "+bad+" no está en el cierre") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}
