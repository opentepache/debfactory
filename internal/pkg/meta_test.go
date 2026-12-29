package pkg

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"strings"
	"testing"

	"debfactory/internal/manifest"
)

func fnm() *manifest.Manifest {
	return &manifest.Manifest{
		Name: "fnm", Version: "1.39.0", Revision: 1, Upstream: "Schniz/fnm",
		Homepage: "https://github.com/Schniz/fnm",
		License:  manifest.License{SPDX: "GPL-3.0-only"},
		LintianOverrides: []manifest.LintianOverride{
			{Tag: "statically-linked-binary", Path: "/usr/bin/fnm", Reason: "Static by design."},
			{Tag: "no-manual-page", Reason: "Upstream ships none."},
		},
	}
}

func TestCopyright(t *testing.T) {
	m := fnm()
	m.License.SPDX = "MIT"
	got := string(Copyright(m, []byte("\nCopyright (c) 2026 Ana\n\nLine two  \n\n")))
	want := "Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/\n" +
		"Upstream-Name: fnm\nSource: https://github.com/Schniz/fnm\n\n" +
		"Files: *\nCopyright: Copyright (c) 2026 Ana\nLicense: MIT\n Copyright (c) 2026 Ana\n .\n Line two\n"
	if got != want {
		t.Errorf("copyright:\n%s\nse esperaba:\n%s", got, want)
	}
}

// TestCopyrightCommonLicense: GPL y Apache remiten a /usr/share/common-licenses
// (lintian da error si se copia el texto completo).
func TestCopyrightCommonLicense(t *testing.T) {
	m := fnm()
	got := string(Copyright(m, []byte("GNU GENERAL PUBLIC LICENSE\nVersion 3\n")))
	want := "License: GPL-3.0-only\n On Debian systems, the complete text of the GNU General Public License version 3\n" +
		" can be found in \"/usr/share/common-licenses/GPL-3\".\n"
	if !strings.HasSuffix(got, want) || strings.Contains(got, "GNU GENERAL PUBLIC LICENSE") {
		t.Errorf("copyright:\n%s", got)
	}
}

func TestCopyrightHolder(t *testing.T) {
	read := func(f string) string {
		b, err := os.ReadFile("../../testdata/licenses/" + f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	m := fnm()
	cases := map[string]string{
		"fnm-v1.39.0-LICENSE":  "Schniz", // GPL: la línea de la FSF y la plantilla no cuentan
		"bob-v4.3.0-LICENSE":   "Copyright (c) 2022 Mordechai hadad and Nethanel Menachem Eitan",
		"buf-v1.75.0-LICENSE":  "Copyright 2020-2026 Buf Technologies, Inc.",
		"aqua-v2.66.1-LICENSE": "Copyright (c) 2021 Shunsuke Suzuki",
	}
	for f, want := range cases {
		if got := copyrightHolder(m, read(f)); got != want {
			t.Errorf("%s: %q; se esperaba %q", f, got, want)
		}
	}
	m.License.Copyright = "2019 Gal Schlezinger"
	if got := copyrightHolder(m, read("fnm-v1.39.0-LICENSE")); got != "2019 Gal Schlezinger" {
		t.Errorf("license.copyright no se usa como respaldo: %q", got)
	}
	// Las plantillas {year} sin rellenar tampoco nombran a nadie.
	if got := copyrightHolder(m, read("air-v1.68.0-LICENSE")); strings.ContainsAny(got, "{}") {
		t.Errorf("air: %q es una plantilla", got)
	}
}

func TestChangelogReproducible(t *testing.T) {
	a, err := Changelog(fnm(), "Juan Pavon <pavon.gnu@gmail.com>", 1772810627)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Changelog(fnm(), "Juan Pavon <pavon.gnu@gmail.com>", 1772810627)
	if !bytes.Equal(a, b) {
		t.Fatal("changelog no determinista")
	}
	// Cabecera gzip: sin nombre (FLG=0), MTIME=0 y XFL=2 (compresión máxima).
	if a[3] != 0 || a[4]|a[5]|a[6]|a[7] != 0 || a[8] != 2 {
		t.Errorf("cabecera gzip = % x", a[:10])
	}
	zr, _ := gzip.NewReader(bytes.NewReader(a))
	text, _ := io.ReadAll(zr)
	want := "fnm (1.39.0-0~tepache1) unstable; urgency=medium\n\n" +
		"  * Repackage upstream release 1.39.0 with debfactory.\n\n" +
		" -- Juan Pavon <pavon.gnu@gmail.com>  Fri, 06 Mar 2026 15:23:47 +0000\n"
	if string(text) != want {
		t.Errorf("changelog:\n%s", text)
	}
}

func TestLintianOverrides(t *testing.T) {
	got := string(LintianOverrides(fnm()))
	want := "# Static by design.\nfnm: statically-linked-binary [usr/bin/fnm]\n" +
		"# Upstream ships none.\nfnm: no-manual-page\n"
	if got != want {
		t.Errorf("overrides:\n%s", got)
	}
	m := fnm()
	m.LintianOverrides = nil
	if LintianOverrides(m) != nil {
		t.Error("sin overrides no debe generarse el archivo")
	}
	if strings.Contains(got, "[/usr") {
		t.Error("la ruta no debe llevar la / inicial")
	}
}

// TestCopyrightCompound: con una licencia compuesta (neovim, "Apache-2.0 AND
// Vim"), el texto de Apache se cambia por la referencia a common-licenses y
// se conservan el preámbulo de upstream y la licencia Vim completa.
func TestCopyrightCompound(t *testing.T) {
	text, err := os.ReadFile("../../testdata/licenses/neovim-v0.12.7-LICENSE.txt")
	if err != nil {
		t.Fatal(err)
	}
	m := &manifest.Manifest{Name: "neovim", Homepage: "https://neovim.io", Upstream: "neovim/neovim",
		License: manifest.License{SPDX: "Apache-2.0 AND Vim"}}
	got := string(Copyright(m, text))
	for _, want := range []string{
		"License: Apache-2.0 AND Vim\n",
		" Neovim is licensed under the terms of the Apache 2.0 license, except for\n",
		" On Debian systems, the complete text of the Apache License, Version 2.0\n can be found in \"/usr/share/common-licenses/Apache-2.0\".\n",
		" VIM LICENSE\n",
		"may apply to some runtime files",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("falta %q en:\n%s", want, got)
		}
	}
	if strings.Contains(got, "TERMS AND CONDITIONS FOR USE") {
		t.Error("el texto completo de Apache sigue en el copyright")
	}
}

// TestLintianOverridesFalsePositive: el archivo de overrides del paquete lleva
// el falso positivo verificado con su motivo y su evidencia.
func TestLintianOverridesFalsePositive(t *testing.T) {
	m := &manifest.Manifest{Name: "atuin",
		LintianOverrides: []manifest.LintianOverride{{Tag: "statically-linked-binary", Reason: "static musl build"}},
		LintianFalsePositives: []manifest.LintianFalsePositive{{Tag: "embedded-library", Path: "/usr/bin/atuin", Context: "libyaml",
			Reason: "yaml-rust2 copies the libyaml error messages", Evidence: "Cargo.lock has yaml-rust2 and no libyaml"}}}
	got := string(LintianOverrides(m))
	want := "# static musl build\natuin: statically-linked-binary\n" +
		"# Falso positivo verificado: yaml-rust2 copies the libyaml error messages\n# Evidencia: Cargo.lock has yaml-rust2 and no libyaml\n" +
		"atuin: embedded-library libyaml [usr/bin/atuin]\n"
	if got != want {
		t.Errorf("overrides =\n%s\nse esperaba\n%s", got, want)
	}
	if lines := OverrideLines(m); len(lines) != 2 || lines[1] != "embedded-library libyaml [usr/bin/atuin]" {
		t.Errorf("OverrideLines = %v", lines)
	}
}

// TestLintianOverridesEmbedded (constitución 1.16.0): la copia embebida
// declarada va al archivo de overrides con biblioteca, versión y motivo.
func TestLintianOverridesEmbedded(t *testing.T) {
	m := &manifest.Manifest{Name: "zig",
		LintianOverrides: []manifest.LintianOverride{{Tag: "statically-linked-binary", Reason: "static build"}},
		EmbeddedLibraries: []manifest.EmbeddedLibrary{{Library: "zlib", Version: "1.3.1", Path: "/usr/bin/zig",
			Reason: "LLVM is linked statically with zlib"}}}
	want := "# static build\nzig: statically-linked-binary\n" +
		"# Copia embebida declarada de zlib 1.3.1 (verificada en el binario): LLVM is linked statically with zlib\n" +
		"zig: embedded-library zlib [usr/bin/zig]\n"
	if got := string(LintianOverrides(m)); got != want {
		t.Errorf("overrides =\n%s\nse esperaba\n%s", got, want)
	}
}
