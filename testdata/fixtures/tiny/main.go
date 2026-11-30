// tepache-tiny es el binario sintético del proyecto de prueba (specs/010,
// research D8): imprime su versión. Las pruebas E2E lo compilan estático para
// amd64 y arm64, arman su release (tar.gz y SHA256SUMS) y lo sirven en local.
package main

import (
	"fmt"
	"os"
)

// version se fija al compilar con -ldflags "-X main.version=<v>".
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] != "--version" {
		fmt.Fprintf(os.Stderr, "uso: tepache-tiny [--version]\n")
		os.Exit(2)
	}
	fmt.Println("tepache-tiny " + version)
}
