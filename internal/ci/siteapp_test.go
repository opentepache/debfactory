package ci

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeApp escribe un opentepache-site falso: un script de shell con body.
func fakeApp(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "opentepache-site")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// fakePublishApp es un opentepache-site falso que copia el site.json
// exportado a published, como si lo subiera, y escribe una línea de resumen.
func fakePublishApp(t *testing.T, published string) string {
	t.Helper()
	return fakeApp(t, `cp "$3/site/site.json" `+published+` || exit 4
s=$(sed -n 's/^  "serial": \([0-9]*\),$/\1/p' `+published+`)
echo "site: serial $s publicado (opentepache-site falso)"`)
}

// shortWaits acorta los reintentos y el límite de tiempo durante la prueba.
func shortWaits(t *testing.T) {
	t.Helper()
	timeout, wait, busy, delay := siteAppTimeout, siteBusyWait, siteBusyFor, siteAppWaitDelay
	siteAppTimeout, siteBusyWait, siteBusyFor, siteAppWaitDelay = 2*time.Second, 10*time.Millisecond, 200*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { siteAppTimeout, siteBusyWait, siteBusyFor, siteAppWaitDelay = timeout, wait, busy, delay })
}

// TestRunSiteApp (specs/011-site-app, T031): la salida 0 pasa; el código 3
// se reintenta; cualquier otro fallo es un error de la etapa site con la
// última línea de stderr.
func TestRunSiteApp(t *testing.T) {
	shortWaits(t)
	ctx := context.Background()
	data := t.TempDir()
	var lines []string
	line := func(s string) { lines = append(lines, s) }

	ok := fakeApp(t, `[ "$1 $2 $3" = "publish --data `+data+`" ] || exit 9
echo "site: serial 1, 18 páginas, 20 KB la mayor; r2: subidas 3, borradas 0 (opentepache-site 1.0.0)"`)
	if err := runSiteApp(ctx, ok, data, line); err != nil {
		t.Fatalf("salida 0: %v", err)
	}
	if len(lines) == 0 || !strings.HasSuffix(lines[len(lines)-1], "(opentepache-site 1.0.0)") {
		t.Errorf("la línea de resumen no llegó al log: %v", lines)
	}

	// Ocupado una vez (el temporizador) y después bien.
	count := filepath.Join(t.TempDir(), "n")
	busyOnce := fakeApp(t, `if [ ! -f `+count+` ]; then touch `+count+`; echo "opentepache-site: hay una operación en curso" >&2; exit 3; fi
echo "site: serial 1 sin cambios en r2; nada que subir (opentepache-site 1.0.0)"`)
	lines = nil
	if err := runSiteApp(ctx, busyOnce, data, line); err != nil {
		t.Fatalf("ocupado y después bien: %v", err)
	}
	if !strings.Contains(strings.Join(lines, "\n"), "reintento") {
		t.Errorf("no avisó del reintento: %v", lines)
	}

	for name, tc := range map[string]struct{ app, want string }{
		"siempre ocupado": {fakeApp(t, `echo "opentepache-site: hay una operación en curso" >&2; exit 3`), "código 3): opentepache-site: hay una operación en curso"},
		"fallo":           {fakeApp(t, `echo "subiendo" >&2; echo "opentepache-site: local: rclone: sin red" >&2; exit 1`), "código 1): opentepache-site: local: rclone: sin red"},
		"atrasado":        {fakeApp(t, `echo "opentepache-site: site.json describe el serial 1" >&2; exit 4`), "código 4)"},
		"ausente":         {filepath.Join(t.TempDir(), "no-existe"), "opentepache-site: fork/exec"},
		"límite":          {fakeApp(t, `sleep 5`), "no terminó en 2s"},
	} {
		err := runSiteApp(ctx, tc.app, data, func(string) {})
		if err == nil || !strings.Contains(err.Error(), "site: ") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// TestSiteAppEnv (research D5): la aplicación no hereda tokens de GitHub ni
// GNUPGHOME; solo PATH, HOME, LANG y TZ.
func TestSiteAppEnv(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "ghs_secreto")
	t.Setenv("GH_TOKEN", "ghs_secreto")
	t.Setenv("GNUPGHOME", "/srv/debfactory/data/gnupg")
	t.Setenv("LANG", "C.UTF-8")
	t.Setenv("RCLONE_CONFIG", "/srv/debfactory/rclone/rclone.conf")
	out := filepath.Join(t.TempDir(), "env")
	app := fakeApp(t, "env > "+out)
	if err := runSiteApp(context.Background(), app, t.TempDir(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	env := string(data)
	for _, bad := range []string{"GITHUB_TOKEN", "GH_TOKEN", "GNUPGHOME", "ghs_"} {
		if strings.Contains(env, bad) {
			t.Errorf("la aplicación heredó %s:\n%s", bad, env)
		}
	}
	if !strings.Contains(env, "LANG=C.UTF-8") || !strings.Contains(env, "PATH=") || !strings.Contains(env, "RCLONE_CONFIG=/srv/debfactory/rclone/rclone.conf") {
		t.Errorf("faltan PATH, LANG o RCLONE_CONFIG:\n%s", env)
	}
}
