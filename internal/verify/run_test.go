package verify

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"debfactory/internal/fetch"
	"debfactory/internal/supply"
)

// TestVerifyAttestationRun (specs/010, T007a): una atestación con su propio
// run (ampliación) se comprueba contra ese run; sin él, contra el de la
// versión (procedencia de la 009), que es lo que sigue pasando con el .deb
// viejo de una versión ampliada.
func TestVerifyAttestationRun(t *testing.T) {
	ctx := context.Background()
	deb := []byte("contenido del .deb")
	orig := &supply.Run{Repo: "opentepache/packages", Workflow: ".github/workflows/main.yml", Ref: "refs/heads/main", Commit: "0ld"}
	ext := supply.Run{Repo: "opentepache/packages", Workflow: ".github/workflows/main.yml", Ref: "refs/heads/main", Commit: "new"}
	f := newRepo(t, deb, fetch.SHA256(deb), orig)
	var got supply.Run
	o := f.opts()
	o.Attest = func(_ context.Context, r supply.Run, _, _ string) error { got = r; return nil }
	if res, _ := Run(ctx, o); !res.Verified || got != *orig {
		t.Errorf("sin run en la atestación: %+v (run %+v)", res, got)
	}
	// La atestación del .deb trae el run de la ampliación.
	path := "/packages/bob/4.3.0-0~tepache1/provenance.json"
	runJSON := fmt.Sprintf(`"run":{"repo":%q,"workflow":%q,"ref":%q,"commit":%q},"digest"`, ext.Repo, ext.Workflow, ext.Ref, ext.Commit)
	f.files[path] = []byte(strings.Replace(string(f.files[path]), `"digest"`, runJSON, 1))
	got = supply.Run{}
	res, _ := Run(ctx, o)
	if !res.Verified || got != ext {
		t.Errorf("con run en la atestación: %+v (run %+v)", res, got)
	}
	if !strings.Contains(strings.Join(res.Steps, "\n"), "commit new") {
		t.Errorf("pasos: %v", res.Steps)
	}
}
