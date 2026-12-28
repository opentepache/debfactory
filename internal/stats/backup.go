package stats

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"debfactory/internal/redact"
	"debfactory/internal/report"
)

// Backup copia el historial a remote (un bucket privado) con rclone. Usa copy,
// que nunca borra en el destino, y no reemplaza un día ya copiado.
func (s *Store) Backup(ctx context.Context, remote string) error {
	if _, err := exec.LookPath("rclone"); err != nil {
		return &report.EnvError{Cause: "falta rclone en el PATH (sudo apt install rclone)"}
	}
	cmd := exec.CommandContext(ctx, "rclone", "copy", "--immutable", "--filter", "+ /meta.json",
		"--filter", "+ /days/[0-9]*.json", "--filter", "- *", s.Dir, strings.TrimRight(remote, "/"))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("stats: copia en %s: %w: %s", remote, err, strings.TrimSpace(redact.String(string(out))))
	}
	return nil
}
