package supply

import (
	"encoding/json"
	"testing"
)

// TestDepsReportJSON: los campos de cargo (specs/014, contracts/level2-rust.md
// §7) salen solo cuando tienen valor; el informe de Zig y Go no cambia.
func TestDepsReportJSON(t *testing.T) {
	b, _ := json.Marshal(&DepsReport{Manager: "cargo", Count: 460, Removed: 3, Regenerated: 1, OK: true})
	if string(b) != `{"manager":"cargo","count":460,"removed":3,"regenerated":1,"ok":true}` {
		t.Errorf("cargo: %s", b)
	}
	b, _ = json.Marshal(&DepsReport{Manager: "go", Count: 4, OK: true})
	if string(b) != `{"manager":"go","count":4,"ok":true}` {
		t.Errorf("go: %s", b)
	}
}
