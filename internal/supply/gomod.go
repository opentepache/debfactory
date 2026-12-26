package supply

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"debfactory/internal/container"
	"debfactory/internal/fetch"
	"debfactory/internal/gomod"
	"debfactory/internal/lock"
)

// GoFetcher vendoriza los módulos de un fuente de Go: deja en out el árbol que
// produce `go mod vendor` y los zips descargados en su caché de módulos
// (specs/013, research D3).
type GoFetcher interface {
	Vendor(ctx context.Context, src, out string) error
}

// GoProxy es el proxy oficial de módulos de Go; la URL de cada módulo en el
// lockfile apunta a su zip ahí.
const GoProxy = "https://proxy.golang.org"

// ResolveGoModules vendoriza los módulos de src con f y verifica cada uno por
// su cuenta: el h1: de su zip (en la caché de módulos modcache, con la
// disposición de GOMODCACHE) MUST ser el que fija el go.sum de upstream.
// Devuelve las dependencias para el lockfile, ordenadas por hash y con los
// reemplazos locales al final. El vendor/ que traiga el fuente no se usa: go
// mod vendor -mod=mod lo ignora y el paquete fuente lo sustituye por out
// (specs/013, research D4). Falla si go modifica go.sum (upstream no lo tiene
// completo) o si no hay ningún módulo que bajar.
func ResolveGoModules(ctx context.Context, src string, f GoFetcher, out, modcache string) ([]lock.Dep, error) {
	sumPath := filepath.Join(src, "go.sum")
	before, _ := os.ReadFile(sumPath)
	if err := f.Vendor(ctx, src, out); err != nil {
		return nil, &FetchError{fmt.Errorf("go mod vendor: %v", err)}
	}
	after, _ := os.ReadFile(sumPath)
	if !bytes.Equal(before, after) {
		return nil, errors.New("go.sum cambió al vendorizar: upstream no lo tiene completo")
	}
	sum, err := gomod.ParseSum(before)
	if err != nil {
		return nil, err
	}
	txt, err := os.ReadFile(filepath.Join(out, "modules.txt"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errors.New("no hay módulos externos que vendorizar; quita deps del manifiesto")
		}
		return nil, err
	}
	mods, err := gomod.ParseModulesTxt(txt)
	if err != nil {
		return nil, err
	}
	var remote, local []lock.Dep
	for _, m := range mods {
		if m.Local() {
			local = append(local, lock.Dep{Name: m.Path, Version: m.Version})
			continue
		}
		path, ver := m.Source()
		id := path + "@" + ver
		want := sum.Hash(path, ver)
		if want == "" {
			return nil, fmt.Errorf("módulo %s: no está en go.sum", id)
		}
		zip := filepath.Join(modcache, "cache", "download", gomod.EscapePath(path), "@v", gomod.EscapePath(ver)+".zip")
		if !fileExists(zip) {
			return nil, fmt.Errorf("módulo %s: go no dejó %s en la caché", id, filepath.Base(zip))
		}
		got, err := gomod.HashZip(zip)
		if err != nil {
			return nil, fmt.Errorf("módulo %s: %v", id, err)
		}
		if got != want {
			return nil, &HashMismatchError{Name: id, URL: proxyURL(path, ver), Declared: want, Got: got, GoModule: true}
		}
		sha, err := fetch.SHA256File(zip)
		if err != nil {
			return nil, err
		}
		remote = append(remote, lock.Dep{Name: m.Path, Version: m.Version, URL: proxyURL(path, ver), Hash: want, SHA256: sha})
	}
	if len(remote) == 0 {
		return nil, errors.New("no hay módulos externos que vendorizar; quita deps del manifiesto")
	}
	sort.Slice(remote, func(i, j int) bool { return remote[i].Hash < remote[j].Hash })
	sort.Slice(local, func(i, j int) bool { return local[i].Name < local[j].Name })
	return append(remote, local...), nil
}

func proxyURL(path, ver string) string {
	return GoProxy + "/" + gomod.EscapePath(path) + "/@v/" + gomod.EscapePath(ver) + ".zip"
}

// ContainerGoFetcher ejecuta `go mod vendor` con el toolchain verificado en un
// contenedor de Debian con red, como el usuario del host (ningún binario de
// upstream corre en el host), con el proxy y la base de checksums oficiales
// y la caché de módulos en modcache.
type ContainerGoFetcher struct {
	toolchain, modcache string
}

// NewContainerGoFetcher prepara la imagen (la misma que usa zig fetch) y la
// caché de módulos.
func NewContainerGoFetcher(ctx context.Context, toolchain, modcache string) (*ContainerGoFetcher, error) {
	if err := ensureFetchImage(ctx); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(modcache, 0o755); err != nil {
		return nil, err
	}
	return &ContainerGoFetcher{toolchain: toolchain, modcache: modcache}, nil
}

// GoFetchEnv es el entorno de go mod vendor (research D3): sin cambio de
// toolchain, proxy y sumdb oficiales, sin excepciones de verificación.
// GOWORK=off: con un go.work en el fuente, go mod vendor no corre.
var GoFetchEnv = []string{
	"GOTOOLCHAIN=local", "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=" + GoProxy, "GOSUMDB=sum.golang.org",
	"GONOSUMDB=", "GOPRIVATE=", "GOINSECURE=", "GOMODCACHE=/cache",
	"GOCACHE=/tmp/gocache", "HOME=/tmp", "PATH=/opt/toolchain/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
}

// Vendor implementa GoFetcher: el fuente se monta de solo lectura (go no
// puede tocar go.mod ni go.sum) y el árbol sale en out. Se monta el padre de
// out porque go mod vendor borra y recrea su directorio de salida.
func (c *ContainerGoFetcher) Vendor(ctx context.Context, src, out string) error {
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	res, err := container.Run(ctx, container.Opts{
		Image:   fetchImage,
		Network: "bridge",
		User:    fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		Env:     GoFetchEnv,
		Workdir: "/src",
		Mounts: []container.Mount{{Src: c.toolchain, Dst: "/opt/toolchain", ReadOnly: true},
			{Src: src, Dst: "/src", ReadOnly: true}, {Src: c.modcache, Dst: "/cache"}, {Src: parent, Dst: "/out"}},
		Cmd: []string{"/opt/toolchain/bin/go", "mod", "vendor", "-o", "/out/" + filepath.Base(out)},
	})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errors.New(strings.Join(container.TailLines(append(res.Stdout, res.Stderr...), 5), " | "))
	}
	return nil
}

// Close no hace nada: cada Vendor es un contenedor de una sola vez.
func (c *ContainerGoFetcher) Close() {}
