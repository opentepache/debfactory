//go:build e2e

package repotest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"debfactory/internal/build"
	"debfactory/internal/srcbuild"
)

// TestE2ELevel2Lintian (specs/010, T042): con lintian real, un .deb de nivel
// 2 con un error falla en level2 build (job de GitHub) y no deja build.json;
// el mismo error silenciado con un override prohibido (no-copyright-file,
// constitución VII) sigue fallando; y un paquete fuente con un error
// (invalid-standards-version) falla en el lintian del .dsc, el mismo
// lint.Run que accept repite en la PC (FR-014).
func TestE2ELevel2Lintian(t *testing.T) {
	ctx := context.Background()
	e := level2Env(t)
	src := t.TempDir()
	if err := e.Level2Source(ctx, "tepache-hello", src, []string{"trixie"}); err != nil {
		t.Fatalf("fuente correcto: %v", err)
	}
	// badDeb arma un .deb sin copyright y, si override, con un override de
	// no-copyright-file.
	badDeb := func(dir string, override bool) string {
		t.Helper()
		root := filepath.Join(dir, "root")
		os.MkdirAll(filepath.Join(root, "DEBIAN"), 0o755)
		os.MkdirAll(filepath.Join(root, "usr/bin"), 0o755)
		os.WriteFile(filepath.Join(root, "usr/bin/tepache-hello"), []byte("#!/bin/sh\necho OpenSSL\n"), 0o755)
		if override {
			os.MkdirAll(filepath.Join(root, "usr/share/lintian/overrides"), 0o755)
			os.WriteFile(filepath.Join(root, "usr/share/lintian/overrides/tepache-hello"), []byte("tepache-hello: no-copyright-file\n"), 0o644)
		}
		os.WriteFile(filepath.Join(root, "DEBIAN/control"), []byte("Package: tepache-hello\nVersion: 1.0.0-0~tepache1+deb13\n"+
			"Architecture: amd64\nMaintainer: OpenTepache <debfactory@opentepache.invalid>\nDescription: prueba\n prueba de lintian\n"), 0o644)
		deb := filepath.Join(dir, "tepache-hello_1.0.0-0~tepache1+deb13_amd64.deb")
		if out, err := exec.Command("dpkg-deb", "--root-owner-group", "-Zgzip", "-b", root, deb).CombinedOutput(); err != nil {
			t.Fatalf("dpkg-deb: %v\n%s", err, out)
		}
		return deb
	}
	for name, override := range map[string]bool{"error en el .deb": false, "override prohibido": true} {
		e.BinaryBuild = func(_ context.Context, spec srcbuild.Spec, out string) (*srcbuild.Binary, error) {
			os.MkdirAll(out, 0o755)
			bi := filepath.Join(out, "tepache-hello_1.0.0-0~tepache1+deb13_amd64.buildinfo")
			os.WriteFile(bi, []byte("Format: 1.0\n"), 0o644)
			return &srcbuild.Binary{Deb: badDeb(out, override), Buildinfo: bi}, nil
		}
		out := t.TempDir()
		err := e.Level2BuildOne(ctx, "tepache-hello", "trixie", "amd64", 0, filepath.Join(src, "trixie"), out, build.Options{Disk: true})
		if err == nil || !strings.Contains(err.Error(), ": lintian:") || !strings.Contains(err.Error(), "no-copyright-file") {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(out, "build.json")); err == nil {
			t.Errorf("%s: dejó build.json", name)
		}
	}
	e.BinaryBuild = nil

	// Paquete fuente con un error (Standards-Version inválido).
	bad := t.TempDir()
	copyDir(t, level2Fixture, bad)
	control := filepath.Join(bad, "tepache-hello", "debian", "control")
	b, _ := os.ReadFile(control)
	os.WriteFile(control, []byte(strings.Replace(string(b), "Standards-Version: 4.7.0", "Standards-Version: banana", 1)), 0o644)
	eb := level2EnvFrom(t, bad)
	err := eb.Level2Source(ctx, "tepache-hello", t.TempDir(), []string{"trixie"})
	if err == nil || !strings.Contains(err.Error(), ": lintian:") || !strings.Contains(err.Error(), "invalid-standards-version") {
		t.Errorf("error en el .dsc: %v", err)
	}
}
