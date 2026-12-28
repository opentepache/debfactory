package stats

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackup(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	s := NewStore(t.TempDir())
	if err := s.Backup(context.Background(), "r2:privado/stats"); err == nil || !strings.Contains(err.Error(), "falta rclone") {
		t.Errorf("sin rclone: %v", err)
	}
	args := filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + args + "\n"
	if err := os.WriteFile(filepath.Join(bin, "rclone"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(context.Background(), "r2:privado/stats/"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(args)
	want := "copy\n--immutable\n--filter\n+ /meta.json\n--filter\n+ /days/[0-9]*.json\n--filter\n- *\n" + s.Dir + "\nr2:privado/stats\n"
	if string(got) != want {
		t.Errorf("rclone %q", got)
	}
	os.WriteFile(filepath.Join(bin, "rclone"), []byte("#!/bin/sh\necho 'sin permiso' >&2\nexit 1\n"), 0o755)
	if err := s.Backup(context.Background(), "r2:privado"); err == nil || !strings.Contains(err.Error(), "sin permiso") {
		t.Errorf("copia fallida: %v", err)
	}
}
