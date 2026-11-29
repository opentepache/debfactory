package ci

import (
	"context"
	"fmt"

	"debfactory/internal/forge"
)

// signedCommit deja heads/<branch> en un commit hijo de base que escribe
// files (ruta relativa al repositorio -> contenido), creado por GitHub con
// createCommitOnBranch: va firmado, y "Require signed commits" en main
// bloquea un PR con algún commit sin firmar aunque se integre con squash
// (specs/009, FR-025, T052).
//
// expect es donde debe estar la rama ("" = no existe), como hacía
// --force-with-lease: si alguien la movió, falla sin tocarla. El commit se
// arma en debfactory-build/<branch> y luego se mueve la rama a él: si la rama
// de un PR apuntara un instante a main, GitHub daría el PR por integrado y lo
// cerraría. La rama auxiliar queda fuera de los prefijos del detector.
func signedCommit(ctx context.Context, gh *forge.Client, branch, expect, base, headline, body string, files map[string][]byte) (string, error) {
	cur, err := gh.GetRef(ctx, branch)
	if err != nil {
		return "", err
	}
	curSHA := ""
	if cur != nil {
		curSHA = cur.Object.SHA
	}
	if curSHA != expect {
		return "", fmt.Errorf("la rama %s cambió desde la lectura (%s, se esperaba %s); vuelve a ejecutar",
			branch, orNone(short(curSHA)), orNone(short(expect)))
	}
	aux := "debfactory-build/" + branch
	if err := gh.DeleteRef(ctx, aux); err != nil {
		return "", err
	}
	if err := gh.CreateRef(ctx, aux, base); err != nil {
		return "", err
	}
	defer gh.DeleteRef(context.Background(), aux)
	head, err := gh.CommitFiles(ctx, aux, base, headline, body, files)
	if err != nil {
		return "", err
	}
	if curSHA == "" {
		err = gh.CreateRef(ctx, branch, head)
	} else {
		err = gh.MoveRef(ctx, branch, head)
	}
	return head, err
}

func orNone(s string) string {
	if s == "" {
		return "ninguna"
	}
	return s
}
