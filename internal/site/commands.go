package site

import (
	"slices"
	"strings"
)

// commands genera los bloques de la portada desde el modelo (research D8 de
// la fase 006; D4 de la 007): el mismo procedimiento deb822 con Signed-By de
// docs/usuario.md del repositorio de paquetes, sin nada que editar a mano y
// sin ninguna suite escrita en el código.
//
//   - detect: toma el codename de /etc/os-release, primero UBUNTU_CODENAME y
//     DEBIAN_CODENAME (los declaran las derivadas: Linux Mint, LMDE,
//     Pop!_OS…) y si no VERSION_CODENAME. Si coincide con una suite
//     configurada, la elige. Si no, la suite catchall de la distribución del
//     sistema (ID), si la hay; en Debian, solo si /etc/debian_version la
//     nombra (sid y testing dicen ".../sid"). Si nada, no escribe el
//     .sources y lo dice.
//   - una orden por suite (add-<suite>), con la suite escrita tal cual: la
//     elige quien sabe su versión, sin leer ningún case de shell.
func commands(m *Model) Commands {
	var named []string              // codenames de todas las suites sin catchall
	catchall := map[string]string{} // la suite catchall de cada distribución
	var distros []string
	for _, s := range m.Repo.Suites {
		if !slices.Contains(distros, s.Distro) {
			distros = append(distros, s.Distro)
		}
		if s.Catchall {
			catchall[s.Distro] = s.Name
			continue
		}
		named = append(named, s.Name)
	}
	// fallback es la rama *) del bloque detect: la catchall de la distribución
	// del sistema.
	var fallback []string
	for _, d := range distros {
		c, ok := catchall[d]
		if !ok {
			continue
		}
		cond := `[ "$ID" = ` + d + ` ]`
		if d == "debian" {
			cond += ` && grep -qs ` + c + ` /etc/debian_version`
		}
		fallback = append(fallback, `{ `+cond+` && echo `+c+`; }`)
	}
	detectCase := `case "$s" in ` + strings.Join(named, "|") + `) echo "$s" ;;`
	if len(fallback) > 0 {
		detectCase += ` *) ` + strings.Join(fallback, " || ") + ` ;;`
	}
	detectCase += ` esac`
	key := m.URL + "/" + m.Repo.Keyring.Path
	prelude := []string{
		"sudo apt-get update && sudo apt-get install -y curl ca-certificates",
		"sudo install -d -m 0755 /etc/apt/keyrings",
		"sudo curl -fsSLo " + m.Repo.Keyring.InstalledAs + " " + key,
	}
	// sources escribe el .sources con suite ("$suite" en el bloque detect, la
	// suite tal cual en los demás).
	sources := func(guard, suite string) []string {
		return []string{
			guard + "sudo tee " + SourcesFile + " >/dev/null <<EOF",
			"Types: deb",
			"URIs: " + m.URL + "/",
			"Suites: " + suite,
			"Components: " + m.Repo.Component,
			"Architectures: " + strings.Join(m.Repo.Architectures, " "),
			"Signed-By: " + m.Repo.Keyring.InstalledAs,
			"EOF",
			"sudo apt-get update",
		}
	}
	lines := func(parts ...[]string) string {
		var out []string
		for _, p := range parts {
			out = append(out, p...)
		}
		return strings.Join(out, "\n")
	}
	detect := []string{
		`suite=$(. /etc/os-release; s="${UBUNTU_CODENAME:-${DEBIAN_CODENAME:-$VERSION_CODENAME}}"; ` + detectCase + `)`,
		`[ -n "$suite" ] || echo "OpenTepache: this distribution is not supported; the repository was not added" >&2`,
	}
	var perSuite []SuiteCommand
	for _, s := range m.Repo.Suites {
		perSuite = append(perSuite, SuiteCommand{Suite: s.Name, Distro: s.Distro, Label: s.Label,
			Command: Command{Step: "add-" + s.Name, Script: lines(prelude, sources("", s.Name))}})
	}
	return Commands{
		Detect: Command{Step: "add", Script: lines(prelude, detect, sources(`[ -n "$suite" ] && `, "$suite"))},
		Suites: perSuite,
		Verify: Command{Step: "verify-key", Script: strings.Join([]string{
			"sudo apt-get install -y gnupg",
			"gpg --show-keys --with-fingerprint " + m.Repo.Keyring.InstalledAs,
		}, "\n")},
		Remove: Command{Step: "remove", Script: strings.Join([]string{
			"sudo rm -f " + SourcesFile + " " + m.Repo.Keyring.InstalledAs,
			"sudo apt-get update",
		}, "\n")},
	}
}
