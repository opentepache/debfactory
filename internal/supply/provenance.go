package supply

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SLSAProvenanceV1 es el tipo de predicado de procedencia SLSA que se verifica.
const SLSAProvenanceV1 = "https://slsa.dev/provenance/v1"

// GitHubReleaseV02 es el tipo de predicado de las atestaciones de release que
// firma GitHub para los releases inmutables: ata cada archivo del release al
// repositorio y al tag.
const GitHubReleaseV02 = "https://in-toto.io/attestation/release/v0.2"

// githubIssuer emite los certificados de los workflows de GitHub Actions.
const githubIssuer = "https://token.actions.githubusercontent.com"

// githubReleaseSigner es la identidad (SAN) del certificado con que GitHub
// firma las atestaciones de release.
const githubReleaseSigner = "https://dotcom.releases.github.com"

// githubTrustedRoot es la raíz de confianza de sigstore de GitHub (sus CA y
// sus autoridades de sello de tiempo; sin Rekor ni registros CT), tal como la
// entrega `gh attestation trusted-root` vía TUF. Las atestaciones de release
// no verifican con la raíz pública de sigstore. Si GitHub rota su CA, las
// atestaciones nuevas dejan de verificar: se actualiza este archivo con la
// línea de fulcio.githubapp.com de `gh attestation trusted-root`.
//
//go:embed github_trusted_root.json
var githubTrustedRoot []byte

// githubTrustedRootIn es la ruta de githubTrustedRoot en el contenedor de cosign.
const githubTrustedRootIn = "/in/github-trusted-root.json"

// Nombres de los tipos de procedencia en los informes y en el sitio.
const (
	KindSLSA    = "slsa"
	KindRelease = "release"
)

// provenanceKinds son los tipos de atestación que se verifican, en orden.
var provenanceKinds = []struct{ predicate, name string }{
	{SLSAProvenanceV1, KindSLSA},
	{GitHubReleaseV02, KindRelease},
}

// Provenance es el resultado de comprobar la procedencia de upstream.
type Provenance struct {
	Present bool     `json:"present"`         // upstream publica procedencia para el archivo
	OK      bool     `json:"ok"`              // verificó cada tipo publicado, con repositorio y tag correctos
	Count   int      `json:"count"`           // atestaciones de los tipos verificables encontradas
	Kinds   []string `json:"kinds,omitempty"` // tipos verificados (slsa, release)
}

// ProvenanceError: upstream publica procedencia para el archivo pero ninguna
// atestación de un tipo verifica con su repositorio y tag (otra fuente, otro
// tag, firma inválida).
type ProvenanceError struct {
	Repo, File string
	Kind       string // KindSLSA o KindRelease
	Origin     AttestOrigin
	Detail     []string
}

func (e *ProvenanceError) Error() string {
	var msg string
	switch {
	case e.Kind == KindRelease:
		msg = fmt.Sprintf("procedencia de %s: ninguna atestación de release de GitHub verifica con %s y el tag %s",
			filepath.Base(e.File), e.Repo, e.Origin.Tag)
	case e.Origin.Workflow != "":
		msg = fmt.Sprintf("procedencia de %s: ninguna atestación SLSA verifica con %s",
			filepath.Base(e.File), e.Origin.identity(e.Repo))
	default:
		msg = fmt.Sprintf("procedencia de %s: ninguna atestación SLSA verifica con %s y %s",
			filepath.Base(e.File), e.Repo, e.Origin.Ref)
	}
	// El motivo de cada atestación rechazada (salida de cosign o comprobación
	// del contenido firmado): sin él, el informe y el issue no dicen la causa.
	if len(e.Detail) > 0 {
		msg += " (" + strings.Join(e.Detail, "; ") + ")"
	}
	return msg
}

// AttestOrigin es el origen que se exige a una atestación de upstream. Tag es
// el tag del release (lo exigen las atestaciones de release). Para las SLSA,
// por defecto Ref es refs/tags/<tag> y Workflow queda vacío: vale cualquier
// workflow de GitHub. Si el manifiesto declara provenance (p. ej. uv publica
// desde main con workflow_dispatch), se exige la identidad exacta del
// firmante: https://github.com/<repo>/<workflow>@<ref>.
type AttestOrigin struct {
	Tag      string
	Ref      string
	Workflow string
}

// TagOrigin es el origen por defecto: el tag del release y su ref.
func TagOrigin(tag string) AttestOrigin { return AttestOrigin{Tag: tag, Ref: "refs/tags/" + tag} }

func (o AttestOrigin) identity(repo string) string {
	return "https://github.com/" + repo + "/" + o.Workflow + "@" + o.Ref
}

// Attestor consulta y verifica la procedencia de upstream (FR-016,
// research D11).
type Attestor struct {
	// List devuelve los bundles de las atestaciones del repositorio para el
	// digest (fetch.GitHub.Attestations).
	List func(ctx context.Context, repo, sha256 string) ([]json.RawMessage, error)
	// RepoID devuelve el id numérico del repositorio (fetch.GitHub.RepoID);
	// lo exigen las atestaciones de release.
	RepoID func(ctx context.Context, repo string) (int64, error)
	// Cosign verifica un bundle con estos argumentos (por defecto, el cosign
	// de Debian en un contenedor).
	Cosign func(ctx context.Context, file, bundle string, args []string) error
}

// Check consulta las atestaciones de file (con ese sha256) y verifica cada
// tipo publicado: de cada uno, al menos una MUST verificar o la versión falla.
//
//   - SLSA v1: emisor de GitHub Actions, repositorio de origen y ref del tag.
//     La identidad del firmante se acepta de cualquier workflow de GitHub:
//     proyectos como aqua firman desde un workflow reutilizable de otro
//     repositorio, así que se exigen las extensiones de origen del certificado.
//   - Release de GitHub: firma de GitHub con su raíz de confianza, y en el
//     contenido firmado, el repositorio (nombre e id) y el tag.
//
// Sin atestaciones de esos tipos: Present=false, sin error.
func (a *Attestor) Check(ctx context.Context, repo string, want AttestOrigin, file, sha256 string) (*Provenance, error) {
	bundles, err := a.List(ctx, repo, sha256)
	if err != nil {
		return nil, err
	}
	p := &Provenance{}
	for _, k := range provenanceKinds {
		var detail []string
		found, ok := false, false
		for _, b := range bundles {
			if predicateType(b) != k.predicate {
				continue
			}
			found = true
			p.Count++
			if ok {
				continue
			}
			var err error
			if k.name == KindSLSA {
				err = a.verifySLSA(ctx, repo, want, file, b)
			} else {
				err = a.verifyRelease(ctx, repo, want, file, b)
			}
			var le lookupError
			switch {
			case err == nil:
				ok = true
			case errors.As(err, &le):
				// La API no respondió: no es una atestación inválida.
				return nil, le.error
			default:
				detail = append(detail, err.Error())
			}
		}
		if !found {
			continue
		}
		p.Present = true
		if !ok {
			return p, &ProvenanceError{Repo: repo, Kind: k.name, Origin: want, File: file, Detail: detail}
		}
		p.Kinds = append(p.Kinds, k.name)
	}
	p.OK = p.Present
	return p, nil
}

// verifySLSA verifica una atestación SLSA v1 con cosign.
func (a *Attestor) verifySLSA(ctx context.Context, repo string, want AttestOrigin, file string, bundle []byte) error {
	args := []string{"verify-blob-attestation", "--new-bundle-format",
		"--type", "slsaprovenance1",
		"--certificate-oidc-issuer", githubIssuer,
		"--certificate-github-workflow-repository", repo,
		"--certificate-github-workflow-ref", want.Ref}
	if want.Workflow != "" {
		args = append(args, "--certificate-identity", want.identity(repo))
	} else {
		args = append(args, "--certificate-identity-regexp", "^https://github.com/")
	}
	return a.cosign(ctx, file, bundle, args)
}

// ReleaseArgs son los argumentos de cosign para una atestación de release:
// raíz de confianza de GitHub e identidad de su firmante. Esa raíz no tiene
// Rekor ni registros CT; el sello de tiempo firmado por GitHub ocupa su lugar
// (la misma política que gh release verify-asset). El certificado no lleva
// emisor OIDC, así que la identidad se fija por el SAN.
func ReleaseArgs() []string {
	return []string{"verify-blob-attestation", "--new-bundle-format",
		"--type", GitHubReleaseV02,
		"--trusted-root", githubTrustedRootIn,
		"--certificate-identity", githubReleaseSigner,
		"--certificate-oidc-issuer-regexp", ".*",
		"--use-signed-timestamps", "--insecure-ignore-tlog", "--insecure-ignore-sct"}
}

// verifyRelease verifica la firma de una atestación de release y después su
// contenido firmado: el certificado de GitHub no nombra el repositorio, así
// que el repositorio (nombre e id, que no cambia al renombrarlo) y el tag se
// comprueban en el predicado.
func (a *Attestor) verifyRelease(ctx context.Context, repo string, want AttestOrigin, file string, bundle []byte) error {
	if want.Tag == "" {
		return errors.New("atestación de release: falta el tag del release")
	}
	if a.RepoID == nil {
		return errors.New("atestación de release: falta la consulta del id del repositorio")
	}
	if err := a.cosign(ctx, file, bundle, ReleaseArgs()); err != nil {
		return err
	}
	st, err := statement(bundle)
	if err != nil {
		return err
	}
	var pred struct {
		Repository   string `json:"repository"`
		RepositoryID string `json:"repositoryId"`
		Tag          string `json:"tag"`
	}
	if err := json.Unmarshal(st.Predicate, &pred); err != nil {
		return fmt.Errorf("atestación de release: predicado ilegible: %v", err)
	}
	if !strings.EqualFold(pred.Repository, repo) {
		return fmt.Errorf("atestación de release del repositorio %q, no de %s", pred.Repository, repo)
	}
	if pred.Tag != want.Tag {
		return fmt.Errorf("atestación de release del tag %q, no de %s", pred.Tag, want.Tag)
	}
	id, err := a.RepoID(ctx, repo)
	if err != nil {
		return lookupError{err}
	}
	if pred.RepositoryID != fmt.Sprint(id) {
		return fmt.Errorf("atestación de release del repositorio con id %q; %s tiene el id %d", pred.RepositoryID, repo, id)
	}
	return nil
}

// lookupError es un fallo al consultar la API durante la verificación (no una
// atestación inválida): Check lo devuelve tal cual, como un fallo de List.
type lookupError struct{ error }

// cosign escribe el bundle en un archivo temporal y lo verifica.
func (a *Attestor) cosign(ctx context.Context, file string, bundle []byte, args []string) error {
	run := a.Cosign
	if run == nil {
		run = runCosign
	}
	f, err := os.CreateTemp("", "debfactory-attestation-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, werr := f.Write(bundle)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	return run(ctx, file, f.Name(), args)
}

// inTotoStatement es la declaración in-toto del sobre DSSE de un bundle.
type inTotoStatement struct {
	PredicateType string          `json:"predicateType"`
	Predicate     json.RawMessage `json:"predicate"`
}

// statement lee la declaración in-toto del sobre DSSE de un bundle.
func statement(bundle []byte) (*inTotoStatement, error) {
	var b struct {
		DSSE struct {
			Payload string `json:"payload"`
		} `json:"dsseEnvelope"`
	}
	if err := json.Unmarshal(bundle, &b); err != nil {
		return nil, fmt.Errorf("bundle ilegible: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(b.DSSE.Payload)
	if err != nil {
		return nil, fmt.Errorf("sobre DSSE ilegible: %v", err)
	}
	var st inTotoStatement
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("declaración in-toto ilegible: %v", err)
	}
	return &st, nil
}

// predicateType lee el tipo de predicado del sobre DSSE de un bundle.
func predicateType(bundle []byte) string {
	st, err := statement(bundle)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(st.PredicateType)
}
