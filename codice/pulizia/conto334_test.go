package pulizia

import (
	"strings"
	"testing"
)

// 3.3.4: l'analisi salta gli stessi nomi che salta la cancellazione sicura (qualunque sia la cartella sopra).
func TestPSRegoleConto(t *testing.T) {
	s := PSRegoleConto()
	for n := range nomiSempre {
		if !strings.Contains(s, "'"+n+"'") {
			t.Errorf("manca %q", n)
		}
	}
	for _, n := range radiciConto {
		if !strings.Contains(s, "'"+n+"'") {
			t.Errorf("manca %q", n)
		}
		if !PercorsoPersonale(`C:\Users\x\AppData\Local\Temp\` + n) {
			t.Errorf("%q non è saltata dalla cancellazione sicura", n)
		}
	}
}
