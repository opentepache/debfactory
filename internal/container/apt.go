package container

import (
	"strconv"
	"strings"
)

// UbuntuFallbackMirror es la réplica a la que se pasa apt cuando una orden
// falla contra archive.ubuntu.com o security.ubuntu.com. Esos nombres
// reparten entre varios servidores de Canonical y alguno puede quedarse
// atrás en una actualización (índice nuevo, paquete aún ausente: 404). apt
// no cambia de servidor ante un 404, y el runner tiende a caer siempre en el
// mismo, así que reintentar sin cambiar de réplica no basta. La réplica de
// Azure sirve el mismo archivo firmado (apt sigue verificando InRelease con
// el llavero de Ubuntu) y está cerca de los runners de GitHub. Las imágenes
// de Debian (deb.debian.org) y las de ports.ubuntu.com no cambian: solo
// reintentan.
const UbuntuFallbackMirror = "http://azure.archive.ubuntu.com/ubuntu/"

// aptAttempts es el número de intentos de una orden de apt.
const aptAttempts = 3

// aptSources son las listas de fuentes de APT de las imágenes oficiales.
const aptSources = "/etc/apt/sources.list /etc/apt/sources.list.d/*"

// AptRetry devuelve un fragmento de sh que corre cmds (órdenes de apt-get
// encadenadas con &&) hasta aptAttempts veces. Tras un fallo cambia las
// fuentes de Ubuntu a UbuntuFallbackMirror, espera y refresca los índices
// antes del siguiente intento; si el último falla, termina con estado 1.
// Sirve igual en un RUN de Dockerfile que dentro de un sh -c con set -eu.
func AptRetry(cmds string) string {
	return aptRetry(cmds, aptSources, 15)
}

func aptRetry(cmds, sources string, pause int) string {
	n := strconv.Itoa(aptAttempts)
	return strings.Join([]string{
		"for debfactory_try in " + seq(aptAttempts) + "; do",
		"if " + cmds + "; then break; fi;",
		`if [ "$debfactory_try" -ge ` + n + ` ]; then exit 1; fi;`,
		`echo "debfactory: apt falló (intento $debfactory_try de ` + n + `); se reintenta con ` + UbuntuFallbackMirror + `" >&2;`,
		"for f in " + sources + "; do if [ -f \"$f\" ]; then sed -i -E 's#https?://(archive|security)\\.ubuntu\\.com/ubuntu/?#" + UbuntuFallbackMirror + "#g' \"$f\"; fi; done;",
		"sleep " + strconv.Itoa(pause) + ";",
		"apt-get update || true;",
		"done",
	}, " ")
}

func seq(n int) string {
	s := make([]string, n)
	for i := range s {
		s[i] = strconv.Itoa(i + 1)
	}
	return strings.Join(s, " ")
}
