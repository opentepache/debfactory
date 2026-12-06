package supply

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"debfactory/internal/fetch"
)

const aquaAMD64 = "1cd648c1835dcdfc60d935a169993f55551cfb948a0f5a442af5b51f2a28a8d1"

// recordedAPI sirve la respuesta grabada de aqua para su digest y 404 para
// cualquier otro (research D11).
func recordedAPI(t *testing.T) *fetch.GitHub {
	t.Helper()
	body, err := os.ReadFile("../../testdata/supply/aqua/attestations-amd64.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "debfactory" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		switch r.URL.Path {
		case "/repos/aquaproj/aqua/attestations/sha256:" + aquaAMD64:
			w.Write(body)
			return
		case "/repos/aquaproj/aqua":
			w.Write([]byte(`{"id": 399811207, "full_name": "aquaproj/aqua"}`))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return &fetch.GitHub{Client: srv.Client(), API: srv.URL}
}

// TestProvenanceDeclaredOrigin (T053): con provenance en el manifiesto, cosign
// exige la identidad exacta del firmante (workflow y ref declarados) en lugar
// de cualquier workflow de GitHub con el tag.
func TestProvenanceDeclaredOrigin(t *testing.T) {
	gh := recordedAPI(t)
	var args []string
	a := &Attestor{List: gh.Attestations, RepoID: gh.RepoID, Cosign: func(_ context.Context, _, _ string, a []string) error {
		if slices.Contains(a, "slsaprovenance1") {
			args = a
		}
		return nil
	}}
	want := AttestOrigin{Tag: "v2.66.1", Ref: "refs/heads/main", Workflow: ".github/workflows/release.yml"}
	if _, err := a.Check(context.Background(), "aquaproj/aqua", want, "aqua.tar.gz", aquaAMD64); err != nil {
		t.Fatal(err)
	}
	for _, w := range [][2]string{
		{"--certificate-github-workflow-ref", "refs/heads/main"},
		{"--certificate-identity", "https://github.com/aquaproj/aqua/.github/workflows/release.yml@refs/heads/main"},
	} {
		i := slices.Index(args, w[0])
		if i < 0 || i+1 >= len(args) || args[i+1] != w[1] {
			t.Errorf("falta %s %s en %v", w[0], w[1], args)
		}
	}
	if slices.Contains(args, "--certificate-identity-regexp") {
		t.Errorf("con origen declarado no se acepta cualquier workflow: %v", args)
	}
	a.Cosign = func(context.Context, string, string, []string) error { return errors.New("identidad distinta") }
	_, err := a.Check(context.Background(), "aquaproj/aqua", want, "aqua.tar.gz", aquaAMD64)
	if err == nil || !strings.Contains(err.Error(), "release.yml@refs/heads/main") {
		t.Errorf("error = %v; se esperaba la identidad exigida", err)
	}
}

// TestProvenance (FR-016): se verifican las atestaciones SLSA v1 y las de
// release de GitHub, cada una con sus argumentos; sin atestaciones no falla.
func TestProvenance(t *testing.T) {
	gh := recordedAPI(t)
	calls := map[string][]string{}
	ok := func(_ context.Context, _, bundle string, args []string) error {
		b, _ := os.ReadFile(bundle)
		calls[predicateType(b)] = args
		return nil
	}
	a := &Attestor{List: gh.Attestations, RepoID: gh.RepoID, Cosign: ok}
	p, err := a.Check(context.Background(), "aquaproj/aqua", TagOrigin("v2.66.1"), "aqua.tar.gz", aquaAMD64)
	if err != nil || !p.Present || !p.OK || p.Count != 2 || !slices.Equal(p.Kinds, []string{KindSLSA, KindRelease}) {
		t.Fatalf("aqua: %+v, %v", p, err)
	}
	if !slices.Equal(calls[GitHubReleaseV02], ReleaseArgs()) {
		t.Errorf("release: argumentos %v", calls[GitHubReleaseV02])
	}
	args := calls[SLSAProvenanceV1]
	for _, want := range [][2]string{
		{"--certificate-github-workflow-repository", "aquaproj/aqua"},
		{"--certificate-github-workflow-ref", "refs/tags/v2.66.1"},
		{"--certificate-oidc-issuer", "https://token.actions.githubusercontent.com"},
		{"--type", "slsaprovenance1"},
	} {
		i := slices.Index(args, want[0])
		if i < 0 || i+1 >= len(args) || args[i+1] != want[1] {
			t.Errorf("falta %s %s en %v", want[0], want[1], args)
		}
	}

	// Ninguna verifica: falla (procedencia de otro repositorio u otro tag).
	a.Cosign = func(context.Context, string, string, []string) error {
		return errors.New("none of the attestations matched")
	}
	p, err = a.Check(context.Background(), "aquaproj/aqua", TagOrigin("v2.66.1"), "aqua.tar.gz", aquaAMD64)
	var pe *ProvenanceError
	if !errors.As(err, &pe) || !p.Present || p.OK || !strings.Contains(err.Error(), "refs/tags/v2.66.1") {
		t.Fatalf("ajena: %+v, %v", p, err)
	}

	// Sin atestaciones: ausente, sin error.
	p, err = a.Check(context.Background(), "aquaproj/aqua", TagOrigin("v2.66.1"), "otro.tar.gz", strings.Repeat("0", 64))
	if err != nil || p.Present || p.OK {
		t.Fatalf("ausente: %+v, %v", p, err)
	}
}

// releaseOnly devuelve la atestación de release grabada de aqua.
func releaseOnly(t *testing.T) []json.RawMessage {
	t.Helper()
	var resp struct {
		Attestations []struct {
			Bundle json.RawMessage `json:"bundle"`
		} `json:"attestations"`
	}
	body, _ := os.ReadFile("../../testdata/supply/aqua/attestations-amd64.json")
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}
	var release []json.RawMessage
	for _, a := range resp.Attestations {
		if predicateType(a.Bundle) == GitHubReleaseV02 {
			release = append(release, a.Bundle)
		}
	}
	if len(release) != 1 {
		t.Fatalf("se esperaba una atestación release/v0.2, hay %d", len(release))
	}
	return release
}

// TestProvenanceRelease: una atestación de release de GitHub sola se
// verifica con la raíz de GitHub y, en su contenido firmado, el repositorio
// (nombre e id) y el tag; cualquier diferencia hace fallar la versión.
func TestProvenanceRelease(t *testing.T) {
	release := releaseOnly(t)
	list := func(context.Context, string, string) ([]json.RawMessage, error) { return release, nil }
	id := func(context.Context, string) (int64, error) { return 399811207, nil }
	var args []string
	ok := func(_ context.Context, _, _ string, a []string) error { args = a; return nil }
	ctx := context.Background()

	a := &Attestor{List: list, RepoID: id, Cosign: ok}
	p, err := a.Check(ctx, "aquaproj/aqua", TagOrigin("v2.66.1"), "aqua.tar.gz", aquaAMD64)
	if err != nil || !p.Present || !p.OK || p.Count != 1 || !slices.Equal(p.Kinds, []string{KindRelease}) {
		t.Fatalf("correcta: %+v, %v", p, err)
	}
	if !slices.Equal(args, ReleaseArgs()) {
		t.Errorf("argumentos %v", args)
	}
	for _, w := range [][2]string{
		{"--trusted-root", githubTrustedRootIn},
		{"--certificate-identity", "https://dotcom.releases.github.com"},
		{"--type", GitHubReleaseV02},
	} {
		i := slices.Index(args, w[0])
		if i < 0 || i+1 >= len(args) || args[i+1] != w[1] {
			t.Errorf("falta %s %s en %v", w[0], w[1], args)
		}
	}
	// Mismo nombre, sin distinguir mayúsculas.
	if _, err := a.Check(ctx, "AquaProj/Aqua", TagOrigin("v2.66.1"), "aqua.tar.gz", aquaAMD64); err != nil {
		t.Errorf("mayúsculas: %v", err)
	}

	fails := []struct {
		name   string
		a      *Attestor
		repo   string
		origin AttestOrigin
		want   string
	}{
		{"otro tag", a, "aquaproj/aqua", TagOrigin("v2.66.0"), `del tag "v2.66.1"`},
		{"otro repositorio", a, "otro/aqua", TagOrigin("v2.66.1"), `del repositorio "aquaproj/aqua"`},
		{"otro id", &Attestor{List: list, Cosign: ok,
			RepoID: func(context.Context, string) (int64, error) { return 1, nil }}, "aquaproj/aqua", TagOrigin("v2.66.1"), "id"},
		{"firma inválida", &Attestor{List: list, RepoID: id,
			Cosign: func(context.Context, string, string, []string) error { return errors.New("signature mismatch") }},
			"aquaproj/aqua", TagOrigin("v2.66.1"), "signature mismatch"},
		{"sin tag", a, "aquaproj/aqua", AttestOrigin{Ref: "refs/heads/main"}, "falta el tag"},
		{"sin RepoID", &Attestor{List: list, Cosign: ok}, "aquaproj/aqua", TagOrigin("v2.66.1"), "id del repositorio"},
	}
	for _, c := range fails {
		p, err := c.a.Check(ctx, c.repo, c.origin, "aqua.tar.gz", aquaAMD64)
		var pe *ProvenanceError
		if !errors.As(err, &pe) || pe.Kind != KindRelease || p.OK || !strings.Contains(strings.Join(pe.Detail, " "), c.want) ||
			!strings.Contains(err.Error(), c.want) { // el motivo llega al informe y al issue
			t.Errorf("%s: %+v, %v (%+v)", c.name, p, err, pe)
		}
	}

	// La API no responde al pedir el id: no es una atestación inválida.
	down := &Attestor{List: list, Cosign: ok,
		RepoID: func(context.Context, string) (int64, error) { return 0, errors.New("HTTP 403") }}
	_, err = down.Check(ctx, "aquaproj/aqua", TagOrigin("v2.66.1"), "aqua.tar.gz", aquaAMD64)
	var pe *ProvenanceError
	if err == nil || errors.As(err, &pe) {
		t.Errorf("API caída: se esperaba un error que no fuera ProvenanceError: %v", err)
	}
}

// TestGitHubTrustedRoot: la raíz embebida es la de GitHub (sus CA y TSA),
// sin Rekor ni registros CT, que es lo que permiten los argumentos.
func TestGitHubTrustedRoot(t *testing.T) {
	var r struct {
		MediaType string `json:"mediaType"`
		CAs       []struct {
			URI string `json:"uri"`
		} `json:"certificateAuthorities"`
		TSAs []struct {
			URI string `json:"uri"`
		} `json:"timestampAuthorities"`
		Tlogs  []json.RawMessage `json:"tlogs"`
		Ctlogs []json.RawMessage `json:"ctlogs"`
	}
	if err := json.Unmarshal(githubTrustedRoot, &r); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r.MediaType, "application/vnd.dev.sigstore.trustedroot+json") || len(r.CAs) == 0 || len(r.TSAs) == 0 {
		t.Fatalf("raíz: %+v", r)
	}
	for _, c := range r.CAs {
		if c.URI != "fulcio.githubapp.com" {
			t.Errorf("CA ajena a GitHub: %s", c.URI)
		}
	}
	for _, c := range r.TSAs {
		if c.URI != "timestamp.githubapp.com" {
			t.Errorf("TSA ajena a GitHub: %s", c.URI)
		}
	}
	if len(r.Tlogs) != 0 || len(r.Ctlogs) != 0 {
		t.Errorf("la raíz de GitHub no tiene Rekor ni CT: %d tlogs, %d ctlogs", len(r.Tlogs), len(r.Ctlogs))
	}
}
