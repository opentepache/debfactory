// Package debfactory embebe los datos de la raíz del repositorio de la
// herramienta que el binario necesita.
package debfactory

import _ "embed"

// BuildPaths es build-paths.txt de esta versión: el conjunto de construcción
// (specs/010, research D3, data-model §3).
//
//go:embed build-paths.txt
var BuildPaths []byte
