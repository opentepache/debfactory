package assemble

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestCheckEmbedded (constitución 1.16.0): la versión embebida del binario
// MUST coincidir con la declarada; si no está o es otra, falla.
func TestCheckEmbedded(t *testing.T) {
	re := regexp.MustCompile(`(?:deflate|inflate) ([0-9]+\.[0-9]+(?:\.[0-9]+)*) Copyright`)
	dir := t.TempDir()
	write := func(name, body string) File {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return File{Dst: "/usr/bin/" + name, Src: p, Mode: 0o755}
	}
	files := []File{
		write("zig", "\x7fELF\x00 deflate 1.3.1 Copyright 1995-2024 \x00 inflate 1.3.1 Copyright 1995-2024 Mark Adler"),
		write("mixed", "deflate 1.2.13 Copyright \x00 inflate 1.3.1 Copyright"),
		write("none", "\x7fELF sin zlib"),
	}
	if err := CheckEmbedded(files, "zlib", "1.3.1", "/usr/bin/zig", re); err != nil {
		t.Errorf("versión declarada: %v", err)
	}
	for _, tc := range []struct{ version, dst, want string }{
		{"1.3", "/usr/bin/zig", "trae 1.3.1"},
		{"1.3.1", "/usr/bin/mixed", "trae 1.2.13, 1.3.1"},
		{"1.3.1", "/usr/bin/none", "no se encontró zlib"},
		{"1.3.1", "/usr/bin/otro", "no está en el paquete"},
	} {
		err := CheckEmbedded(files, "zlib", tc.version, tc.dst, re)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: error = %v, se esperaba %q", tc.dst, tc.version, err, tc.want)
		}
	}
}
