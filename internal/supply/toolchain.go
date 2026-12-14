package supply

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"debfactory/internal/fetch"
	"debfactory/internal/manifest"
)

// ToolchainResult es un toolchain descargado y verificado.
type ToolchainResult struct {
	Arch    string
	URL     string
	SHA256  string
	SigURL  string // vacío si upstream no firma el toolchain
	SigSHA  string
	Tarball string // en la caché del fetcher
}

// FetchToolchain descarga el toolchain de una arquitectura, comprueba su
// sha256 (want; vacío en lock) y su firma fijada (FR-001). Con want vacío, el
// tarball y la firma verificados entran en la caché.
func FetchToolchain(ctx context.Context, f *fetch.Fetcher, v *Verifier, t *manifest.Toolchain, arch, want, wantSig string) (*ToolchainResult, error) {
	url, err := t.RenderURL(t.URL, arch)
	if err != nil {
		return nil, err
	}
	path, sha, err := f.Get(ctx, url, want)
	if err != nil {
		return nil, fmt.Errorf("toolchain %s %s (%s): %w", t.Name, t.Version, arch, err)
	}
	r := &ToolchainResult{Arch: arch, URL: url, SHA256: sha, Tarball: path}
	if t.Signing != nil {
		r.SigURL, err = t.RenderURL(t.Signing.URL(), arch)
		if err != nil {
			return nil, err
		}
		sigPath, sigSHA, err := f.Get(ctx, r.SigURL, wantSig)
		if err != nil {
			if want == "" {
				fetch.Discard(path)
			}
			return nil, fmt.Errorf("firma del toolchain: %w", err)
		}
		if err := v.Verify(ctx, t.Signing, path, sigPath); err != nil {
			if want == "" {
				fetch.Discard(path)
				fetch.Discard(sigPath)
			}
			return nil, err
		}
		r.SigSHA = sigSHA
		if wantSig == "" {
			if _, err := f.Commit(sigPath, sigSHA); err != nil {
				return nil, err
			}
		}
	}
	if want == "" {
		if r.Tarball, err = f.Commit(path, sha); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// ComponentResult es un componente del toolchain descargado y verificado.
type ComponentResult struct {
	URL, SHA256    string
	SigURL, SigSHA string // vacíos si el toolchain no se firma
	Tarball        string // en la caché del fetcher
}

// FetchToolchainComponents baja cada componente de toolchain.components y
// su firma, y verifica la firma con la llave del toolchain (specs/014,
// research D1). want y wantSig son los sha256 del lockfile (URL -> sha256);
// vacíos en lock, donde lo verificado entra en la caché.
func FetchToolchainComponents(ctx context.Context, f *fetch.Fetcher, v *Verifier, t *manifest.Toolchain,
	want, wantSig map[string]string) ([]ComponentResult, error) {
	var out []ComponentResult
	for _, c := range t.Components {
		url, err := t.ComponentURL(c.URL)
		if err != nil {
			return nil, err
		}
		if want != nil && want[url] == "" {
			return nil, fmt.Errorf("componente %s: no está en el lockfile", url)
		}
		path, sha, err := f.Get(ctx, url, want[url])
		if err != nil {
			return nil, fmt.Errorf("componente del toolchain %s: %w", url, err)
		}
		r := ComponentResult{URL: url, SHA256: sha, Tarball: path}
		if c.Signature != "" && t.Signing != nil && t.Signing.GPG != nil {
			if r.SigURL, err = t.ComponentURL(c.Signature); err != nil {
				return nil, err
			}
			sigPath, sigSHA, err := f.Get(ctx, r.SigURL, wantSig[r.SigURL])
			if err != nil {
				if want == nil {
					fetch.Discard(path)
				}
				return nil, fmt.Errorf("firma del componente %s: %w", url, err)
			}
			sig := &manifest.Signing{GPG: &manifest.GPGSig{Fingerprint: t.Signing.GPG.Fingerprint, KeyFile: t.Signing.GPG.KeyFile, File: c.Signature}}
			if err := v.Verify(ctx, sig, path, sigPath); err != nil {
				if want == nil {
					fetch.Discard(path)
					fetch.Discard(sigPath)
				}
				return nil, err
			}
			r.SigSHA = sigSHA
			if wantSig[r.SigURL] == "" {
				if _, err := f.Commit(sigPath, sigSHA); err != nil {
					return nil, err
				}
			}
		}
		if want == nil {
			if r.Tarball, err = f.Commit(path, sha); err != nil {
				return nil, err
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// ExtractToolchain extrae el tarball del toolchain en dst sin su directorio
// superior (zig queda en dst/zig; go, en dst/bin/go). Usa el tar de Debian:
// solo extrae, no ejecuta nada de upstream.
//
// Si es un instalador oficial de Rust (rust-installer-version y components en
// su raíz), combina en dst los componentes rustc, cargo y rust-std-<triple>
// sin sus manifest.in, y luego cada tarball de components (rust-std de otro
// objetivo). Nunca ejecuta install.sh (specs/014, research D2). Zig y Go
// pasan triple vacío y ningún componente.
func ExtractToolchain(ctx context.Context, tarball, dst, triple string, components []string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	raw := dst
	if triple != "" || len(components) > 0 {
		var err error
		if raw, err = os.MkdirTemp(filepath.Dir(dst), ".toolchain-"); err != nil {
			return err
		}
		defer os.RemoveAll(raw)
	}
	var members []string
	if raw != dst {
		// Del instalador de Rust solo se extrae lo que se combina: rust-docs
		// y las herramientas opcionales son decenas de miles de archivos.
		members = []string{"rust-installer-version", "components", "rustc", "cargo", "rust-std-" + triple}
	}
	if err := untar(ctx, tarball, raw, members...); err != nil && (members == nil || !strings.Contains(err.Error(), "Not found in archive")) {
		// Un componente que falta lo informa mergeRust con su nombre.
		return fmt.Errorf("extraer el toolchain: %v", err)
	}
	if raw == dst {
		return nil
	}
	if !fileExists(filepath.Join(raw, "rust-installer-version")) {
		return errors.New("el toolchain no es un instalador de Rust (falta rust-installer-version)")
	}
	if err := mergeRust(raw, dst, []string{"rustc", "cargo", "rust-std-" + triple}); err != nil {
		return err
	}
	for _, c := range components {
		tmp, err := os.MkdirTemp(filepath.Dir(dst), ".component-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		if err := untar(ctx, c, tmp); err != nil {
			return fmt.Errorf("extraer el componente %s: %v", filepath.Base(c), err)
		}
		list, err := os.ReadFile(filepath.Join(tmp, "components"))
		if err != nil || !fileExists(filepath.Join(tmp, "rust-installer-version")) {
			return fmt.Errorf("el componente %s no es un instalador de Rust", filepath.Base(c))
		}
		if err := mergeRust(tmp, dst, strings.Fields(string(list))); err != nil {
			return err
		}
	}
	return nil
}

// untar extrae tarball en dst sin su directorio superior. Con members, solo
// esas entradas (y su contenido) del directorio superior.
func untar(ctx context.Context, tarball, dst string, members ...string) error {
	args := []string{"-xf", tarball, "-C", dst, "--strip-components=1", "--no-same-owner", "--no-same-permissions"}
	if len(members) > 0 {
		args = append(args, "--wildcards", "--no-wildcards-match-slash")
		for _, m := range members {
			args = append(args, "*/"+m)
		}
	}
	cmd := exec.CommandContext(ctx, "tar", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C") // mensajes de tar sin traducir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

// mergeRust mueve a dst el contenido de cada componente de un instalador de
// Rust (raw/<componente>/…), sin su manifest.in. Falta uno: error que lo
// nombra.
func mergeRust(raw, dst string, names []string) error {
	listed, _ := os.ReadFile(filepath.Join(raw, "components"))
	have := strings.Fields(string(listed))
	for _, n := range names {
		// El nombre sale del archivo components del tarball: solo un nombre,
		// nunca una ruta que salga de raw.
		if n == "." || n == ".." || strings.ContainsAny(n, `/\`) {
			return fmt.Errorf("el instalador de Rust trae un componente con nombre inválido: %q", n)
		}
		src := filepath.Join(raw, n)
		if !slices.Contains(have, n) || !dirExists(src) {
			return fmt.Errorf("el instalador de Rust no trae el componente %s", n)
		}
		err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			if rel == "." {
				return nil
			}
			if rel == "manifest.in" {
				return nil
			}
			to := filepath.Join(dst, rel)
			if d.IsDir() {
				return os.MkdirAll(to, 0o755)
			}
			if fileExists(to) {
				return fmt.Errorf("el componente %s repite %s", n, rel)
			}
			return os.Rename(p, to)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
