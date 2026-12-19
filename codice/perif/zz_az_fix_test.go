package perif

import (
	"strings"
	"testing"
)

// 3.3.3 (AZ6 1): anche il "Ripara" del riquadro driver passa da Test-PerifSicura prima di ogni
// riavvio; da 19041 solo pnputil, spegni e riaccendi solo sui Windows vecchi.
func TestFixScriptFiltroPrimaDelRiavvio(t *testing.T) {
	s := FixScript()
	def := strings.Index(s, "function Test-PerifSicura")
	f := strings.Index(s, "if (-not (Test-PerifSicura $cl $id $nome)) {")
	b := strings.Index(s, "if ($build -ge 19041) {")
	r := strings.Index(s, "'/restart-device")
	d := strings.Index(s, "Disable-PnpDevice")
	if def < 0 || f < 0 || b < 0 || r < 0 || d < 0 || !(def < f && f < b && b < r && r < d) {
		t.Fatalf("ordine sbagliato: definizione %d, filtro %d, ramo %d, restart-device %d, Disable %d", def, f, b, r, d)
	}
	if strings.Count(s, "'/restart-device") != 1 || strings.Count(s, "Disable-PnpDevice") != 1 || strings.Count(s, "Test-PerifSicura $cl") != 1 {
		t.Error("un altro riavvio fuori dal filtro")
	}
	// il ramo vecchio (Disable/Enable) sta nell'else del 19041, non dopo un pnputil fallito
	if e := strings.Index(s[r:], "} else {"); e < 0 || r+e > d {
		t.Error("spegni e riaccendi deve stare solo nel ramo dei Windows vecchi")
	}
	if !strings.Contains(s, "Tasso non la riavvia da solo: riavvia il PC.") {
		t.Error("manca la frase per le periferiche che Tasso non riavvia")
	}
}
