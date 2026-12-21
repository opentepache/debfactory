package watch

import (
	"slices"
	"testing"
)

// TestPatchedVersions: research D2.
func TestPatchedVersions(t *testing.T) {
	cases := map[string][]string{
		"v0.172.3":      {"0.172.3"},
		"0.171.1":       {"0.171.1"},
		">= 1.2.3":      {"1.2.3"},
		"1.2.3, 2.0.1":  {"1.2.3", "2.0.1"},
		"= v2.0.0":      {"2.0.0"},
		"":              nil,
		"unknown":       nil,
		"< 1.0.0":       nil,
		"1.2.3 or 1.3":  nil,
		" v1.0.0 , x ":  {"1.0.0"},
		"26.1":          {"26.1"},
		"v1.2.3-beta.1": {"1.2.3-beta.1"},
	}
	for in, want := range cases {
		if got := PatchedVersions(in); !slices.Equal(got, want) {
			t.Errorf("PatchedVersions(%q) = %q; se esperaba %q", in, got, want)
		}
	}
}

// TestFixes: FR-001 y la regla de serie (aclaraciones 1 y 5).
func TestFixes(t *testing.T) {
	adv := func(id string, patched ...string) Advisory {
		return Advisory{ID: id, Patched: patched}
	}
	cases := []struct {
		name       string
		current, v string
		advs       []Advisory
		want       []string
	}{
		{"la versión corregida", "0.172.2", "0.172.3", []Advisory{adv("GHSA-a", "0.172.3")}, []string{"GHSA-a"}},
		{"misma serie, posterior", "0.172.2", "0.172.4", []Advisory{adv("GHSA-a", "0.172.3")}, []string{"GHSA-a"}},
		{"otra serie", "0.172.2", "0.173.0", []Advisory{adv("GHSA-a", "0.172.3")}, nil},
		{"anterior a la corregida", "0.172.1", "0.172.2", []Advisory{adv("GHSA-a", "0.172.3")}, nil},
		{"current ya corregida", "0.172.3", "0.172.4", []Advisory{adv("GHSA-a", "0.172.3")}, nil},
		{"current posterior", "0.172.4", "0.172.5", []Advisory{adv("GHSA-a", "0.172.3")}, nil},
		{"retirado", "0.172.2", "0.172.3", []Advisory{{ID: "GHSA-a", Withdrawn: true, Patched: []string{"0.172.3"}}}, nil},
		{"sin versión corregida", "0.172.2", "0.172.3", []Advisory{adv("GHSA-a")}, nil},
		{"P sin puntos: solo P", "4", "5", []Advisory{adv("GHSA-a", "5")}, []string{"GHSA-a"}},
		{"P sin puntos: no la siguiente", "4", "6", []Advisory{adv("GHSA-a", "5")}, nil},
		{"dos componentes", "26.0", "26.3", []Advisory{adv("GHSA-a", "26.1")}, []string{"GHSA-a"}},
		{"10 no es serie de 1", "1.0.9", "1.10.0", []Advisory{adv("GHSA-a", "1.1.0")}, nil},
		{"varias P, una de la serie", "1.2.0", "2.0.5", []Advisory{adv("GHSA-a", "1.2.9", "2.0.1")}, []string{"GHSA-a"}},
		{"ordenados y sin repetidos", "0.171.0", "0.171.2", []Advisory{
			adv("GHSA-z", "0.171.2"), adv("GHSA-b", "0.171.1"), adv("GHSA-z", "0.171.2"),
		}, []string{"GHSA-b", "GHSA-z"}},
		{"severidad vacía cuenta", "0.172.2", "0.172.3", []Advisory{{ID: "GHSA-a", Severity: "", Patched: []string{"0.172.3"}}}, []string{"GHSA-a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, a := range Fixes(c.current, c.v, c.advs) {
				got = append(got, a.ID)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("Fixes(%s, %s) = %q; se esperaba %q", c.current, c.v, got, c.want)
			}
		})
	}
}
