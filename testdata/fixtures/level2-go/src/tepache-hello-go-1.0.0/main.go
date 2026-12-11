// tepache-hello-go imprime un saludo partido con shlex: el paquete de prueba
// del nivel 2 en Go de OpenTepache (debfactory, specs/013).
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/google/shlex"
)

func main() {
	words, err := shlex.Split(`hello "from OpenTepache"`)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(strings.Join(words, ", "))
}
