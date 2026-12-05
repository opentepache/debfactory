package assemble

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/manifest"
)

// TestInstallDir: un src terminado en "/" instala todos los archivos del
// directorio con su estructura y su modo (como el runtime de neovim); un
// directorio vacío, inexistente o con un enlace simbólico falla.
func TestInstallDir(t *testing.T) {
	dir := extracted(t, map[string]os.FileMode{
		"nvim-linux-amd64/bin/nvim":                             0o755,
		"nvim-linux-amd64/share/nvim/runtime/syntax/c.vim":      0o644,
		"nvim-linux-amd64/share/nvim/runtime/lua/vim/_init.lua": 0o644,
		"nvim-linux-amd64/share/nvim/runtime/scripts/less.sh":   0o755,
		"nvim-linux-amd64/lib/nvim/parser/c.so":                 0o644,
	})
	m := baseManifest(
		manifest.InstallItem{Src: "nvim-linux-{{arch}}/bin/nvim", Dst: "/usr/bin/"},
		manifest.InstallItem{Src: "nvim-linux-{{arch}}/share/nvim/runtime/", Dst: "/usr/share/nvim/runtime/"},
		manifest.InstallItem{Src: "nvim-linux-{{arch}}/lib/nvim/", Dst: "/usr/lib/nvim/"},
	)
	files, err := Install(m, "amd64", dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err = Sorted(files)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.Dst+" "+f.Mode.String())
	}
	want := []string{
		"/usr/bin/nvim -rwxr-xr-x",
		"/usr/lib/nvim/parser/c.so -rw-r--r--",
		"/usr/share/nvim/runtime/lua/vim/_init.lua -rw-r--r--",
		"/usr/share/nvim/runtime/scripts/less.sh -rwxr-xr-x",
		"/usr/share/nvim/runtime/syntax/c.vim -rw-r--r--",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Install = %v\nse esperaba %v", got, want)
	}

	cases := []struct {
		name, src, want string
		setup           func()
	}{
		{"no existe", "nada/", `no existe el directorio "nada/"`, nil},
		{"vacío", "vacio/", `el directorio "vacio/" no tiene archivos`, func() { os.MkdirAll(filepath.Join(dir, "vacio", "sub"), 0o755) }},
		{"enlace simbólico", "nvim-linux-amd64/share/", "no es un archivo regular", func() {
			os.Symlink("/etc/passwd", filepath.Join(dir, "nvim-linux-amd64/share/nvim/runtime/fuera"))
		}},
	}
	for _, c := range cases {
		if c.setup != nil {
			c.setup()
		}
		_, err := Install(baseManifest(manifest.InstallItem{Src: c.src, Dst: "/usr/share/x/"}), "amd64", dir)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (se esperaba %q)", c.name, err, c.want)
		}
	}
}

// TestInstallDirExclude: exclude quita de un directorio un archivo exacto o un
// subdirectorio entero (como el netlink.h con texto no libre del lib/ de zig);
// una exclusión que no coincide con nada hace fallar la construcción.
func TestInstallDirExclude(t *testing.T) {
	dir := extracted(t, map[string]os.FileMode{
		"zig/zig":             0o755,
		"zig/lib/std/std.zig": 0o644,
		"zig/lib/libc/include/generic-freebsd/netlink/netlink.h": 0o644,
		"zig/lib/libc/include/generic-freebsd/sys/md5.h":         0o644,
		"zig/lib/libc/include/any-linux-any/linux/tls.h":         0o644,
		"zig/lib/libc/mingw/crt/crtexe.c":                        0o644,
	})
	lib := manifest.InstallItem{Src: "zig/lib/", Dst: "/usr/lib/zig/", Exclude: []manifest.InstallExclude{
		{Path: "libc/include/generic-freebsd/netlink/netlink.h", Reason: "IETF RFC text that forbids modification"},
		{Path: "libc/mingw/", Reason: "test: a whole subdirectory"},
	}}
	files, err := Install(baseManifest(lib), "amd64", dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.Dst)
	}
	slices.Sort(got)
	want := []string{
		"/usr/lib/zig/libc/include/any-linux-any/linux/tls.h",
		"/usr/lib/zig/libc/include/generic-freebsd/sys/md5.h",
		"/usr/lib/zig/std/std.zig",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Install = %v\nse esperaba %v", got, want)
	}
	lib.Exclude = append(lib.Exclude, manifest.InstallExclude{Path: "libc/include/generic-freebsd/netlink/otro.h", Reason: "stale"})
	_, err = Install(baseManifest(lib), "amd64", dir)
	if err == nil || !strings.Contains(err.Error(), `install[0].exclude[2]: "libc/include/generic-freebsd/netlink/otro.h" no está en zig/lib/`) {
		t.Errorf("exclusión sin coincidencia: %v", err)
	}
}
