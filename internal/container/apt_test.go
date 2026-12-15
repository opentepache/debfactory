package container

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeApt deja en dir un apt-get falso que anota cada llamada en log. Con
// mode "stale", "install" falla mientras las fuentes apunten a los servidores
// de Canonical (el 404 de un servidor atrasado); con "broken", siempre falla.
func fakeApt(t *testing.T, dir, sources, log, mode string) {
	t.Helper()
	script := `#!/bin/sh
echo "$*" >> ` + log + `
[ "$1" = update ] && exit 0
case ` + mode + ` in
stale) grep -q azure.archive.ubuntu.com ` + sources + ` ;;
broken) exit 100 ;;
*) exit 0 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "apt-get"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

const ubuntuSources = `Types: deb
URIs: http://archive.ubuntu.com/ubuntu/
Suites: noble noble-updates noble-backports

Types: deb
URIs: http://security.ubuntu.com/ubuntu/
Suites: noble-security
`

func runRetry(t *testing.T, mode string) (exit int, calls []string, sources string) {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "ubuntu.sources")
	log := filepath.Join(dir, "log")
	if err := os.WriteFile(src, []byte(ubuntuSources), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeApt(t, dir, src, log, mode)
	script := "set -eu\n" + aptRetry("apt-get update && apt-get install -y foo", src+" "+filepath.Join(dir, "missing.list"), 0) + "\necho fin\n"
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); ok {
		exit = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	} else if !strings.Contains(string(out), "fin") {
		t.Fatalf("el script no siguió tras el reintento:\n%s", out)
	}
	b, _ := os.ReadFile(log)
	got, _ := os.ReadFile(src)
	return exit, strings.Split(strings.TrimSpace(string(b)), "\n"), string(got)
}

func TestAptRetryFirstTry(t *testing.T) {
	exit, calls, src := runRetry(t, "ok")
	if exit != 0 || len(calls) != 2 || src != ubuntuSources {
		t.Fatalf("exit=%d calls=%q fuentes cambiadas=%v", exit, calls, src != ubuntuSources)
	}
}

func TestAptRetryFallbackMirror(t *testing.T) {
	exit, calls, src := runRetry(t, "stale")
	if exit != 0 {
		t.Fatalf("exit=%d, calls=%q", exit, calls)
	}
	// update + install fallido, update tras cambiar de réplica, update + install.
	want := []string{"update", "install -y foo", "update", "update", "install -y foo"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %q, want %q", calls, want)
	}
	if strings.Contains(src, "//archive.ubuntu.com") || strings.Contains(src, "security.ubuntu.com") ||
		strings.Count(src, "URIs: "+UbuntuFallbackMirror+"\n") != 2 {
		t.Fatalf("fuentes sin la réplica de respaldo:\n%s", src)
	}
}

func TestAptRetryGivesUp(t *testing.T) {
	exit, calls, _ := runRetry(t, "broken")
	if exit != 1 {
		t.Fatalf("exit=%d, want 1", exit)
	}
	installs := 0
	for _, c := range calls {
		if strings.HasPrefix(c, "install") {
			installs++
		}
	}
	if installs != aptAttempts {
		t.Fatalf("%d intentos, want %d (%q)", installs, aptAttempts, calls)
	}
}

func TestAptRetryDebianUntouched(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "debian.sources")
	orig := "URIs: http://deb.debian.org/debian\nURIs: http://ports.ubuntu.com/ubuntu-ports/\n"
	if err := os.WriteFile(src, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeApt(t, dir, src, filepath.Join(dir, "log"), "broken")
	cmd := exec.Command("sh", "-c", aptRetry("apt-get install -y foo", src, 0))
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	_ = cmd.Run()
	if got, _ := os.ReadFile(src); string(got) != orig {
		t.Fatalf("fuentes de Debian/ports cambiadas:\n%s", got)
	}
}
