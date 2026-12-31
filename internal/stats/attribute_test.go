package stats

import (
	"path/filepath"
	"strings"
	"testing"
)

// sha da un sha256 de prueba a partir de un dígito hexadecimal.
func sha(c string) string { return strings.Repeat(c, 64) }

// testAudit: fd (nivel 1) con dos versiones, la primera purgada; dive (nivel 2)
// con una suite añadida después; bat retirado.
var testAudit = strings.Join([]string{
	`{"seq":1,"time":"2026-11-01T00:00:00Z","op":"publish","package":"fd","version":"1.0-0~tepache1","debs":{"amd64":"` + sha("1") + `","arm64":"` + sha("2") + `"}}`,
	`{"seq":2,"time":"2026-12-10T00:00:00Z","op":"publish","package":"dive","version":"0.1-0~tepache1","level":2,"builds":{"trixie":{"version":"0.1-0~tepache1+deb13","debs":{"amd64":"` + sha("3") + `"}}}}`,
	`{"seq":3,"time":"2026-12-11T00:00:00Z","op":"extend","package":"dive","version":"0.1-0~tepache1","level":2,"builds":{"noble":{"version":"0.1-0~tepache1+ubuntu24.04","debs":{"amd64":"` + sha("4") + `"}}}}`,
	`{"seq":4,"time":"2026-12-12T00:00:00Z","op":"publish","package":"fd","version":"1.1-0~tepache1","debs":{"amd64":"` + sha("5") + `"}}`,
	`{"seq":5,"time":"2026-12-13T00:00:00Z","op":"publish","package":"bat","version":"2.0-0~tepache1","debs":{"amd64":"` + sha("6") + `"}}`,
	`{"seq":6,"time":"2026-12-14T00:00:00Z","op":"retire","package":"bat","version":"2.0-0~tepache1"}`,
}, "\n") + "\n"

func testIndex(t *testing.T) *Index {
	t.Helper()
	ix, err := LoadIndex(writeFile(t, filepath.Join(t.TempDir(), "audit.jsonl"), testAudit))
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func poolURL(pkg, c string) string {
	return "/pool/main/" + pkg[:1] + "/" + pkg + "/" + sha(c) + ".deb"
}

func TestLookup(t *testing.T) {
	ix := testIndex(t)
	for path, want := range map[string]Artifact{
		poolURL("fd", "1"):   {"fd", "1.0-0~tepache1", "amd64"},
		poolURL("fd", "2"):   {"fd", "1.0-0~tepache1", "arm64"},
		poolURL("dive", "3"): {"dive", "0.1-0~tepache1+deb13", "amd64"},
		poolURL("dive", "4"): {"dive", "0.1-0~tepache1+ubuntu24.04", "amd64"},
		poolURL("bat", "6"):  {"bat", "2.0-0~tepache1", "amd64"},
	} {
		if a, ok := ix.Lookup(path); !ok || a != want {
			t.Errorf("%s: %+v %v", path, a, ok)
		}
	}
	// Nivel 2: el nombre del .deb, tal como lo pide APT y sin codificar.
	for path, want := range map[string]Artifact{
		"/pool/main/d/dive/dive_0.1-0%7etepache1%2bdeb13_amd64.deb":       {"dive", "0.1-0~tepache1+deb13", "amd64"},
		"/pool/main/d/dive/dive_0.1-0~tepache1+deb13_amd64.deb":           {"dive", "0.1-0~tepache1+deb13", "amd64"},
		"/pool/main/d/dive/dive_0.1-0%7Etepache1%2Bubuntu24.04_amd64.deb": {"dive", "0.1-0~tepache1+ubuntu24.04", "amd64"},
	} {
		if a, ok := ix.Lookup(path); !ok || a != want {
			t.Errorf("%s: %+v %v", path, a, ok)
		}
	}
	for _, path := range []string{
		"/pool/main/d/dive/dive_0.2-0%7etepache1%2bdeb13_amd64.deb", // versión nunca publicada
		"/pool/main/f/fd/dive_0.1-0%7etepache1%2bdeb13_amd64.deb",   // el paquete de la ruta es otro
		"/pool/main/f/fd/fd_1.0-0%7etepache1_amd64.deb",             // nivel 1: nunca se sirve con nombre
		"/pool/main/d/dive/dive_0.1-0%zz.deb",
		poolURL("fd", "f"),  // sha desconocido
		poolURL("bat", "1"), // el sha es de fd
		"/pool/main/f/../fd/" + sha("1") + ".deb",
		"/pool/main/f/fd/x/" + sha("1") + ".deb",
		"/pool/main/f/fd/" + sha("1") + ".deb?x",
		"/pool/x.deb", "",
	} {
		if a, ok := ix.Lookup(path); ok {
			t.Errorf("%q se atribuyó a %+v", path, a)
		}
	}
	if !ix.Has("bat") || ix.Has("nada") {
		t.Error("Has")
	}
}

func TestLoadIndexErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	if _, err := LoadIndex(path); err == nil {
		t.Error("sin auditoría debía fallar")
	}
	if _, err := LoadIndex(writeFile(t, path, testAudit+"{dañada\n")); err == nil || !strings.Contains(err.Error(), "línea 7") {
		t.Errorf("línea dañada: %v", err)
	}
}
