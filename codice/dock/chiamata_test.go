package dock

import "testing"

func TestEChiamata(t *testing.T) {
	casi := []struct {
		titolo, testo string
		vuole         bool
	}{
		{"Call of Duty?", "Stasera alle 21", false},
		{"Marco", "Call of Duty?", false},
		{"Chiamata persa", "Mario Rossi", false},
		{"Mario Rossi", "Chiamata persa", false},
		{"Missed call", "Mario", false},
		{"Appel manqué", "Mario", false},
		{"Team", "join the call now", false},
		{"Chiamata", "", false},
		{"Chiamata in arrivo", "Mario Rossi", true},
		{"Mario Rossi", "Chiamata vocale in arrivo", true},
		{"Incoming call", "Discord", true},
		{"Mario is calling you", "", true},
		{"Llamada entrante", "", true},
		{"Appel entrant", "", true},
		{"Mario t’appelle", "", true},
		{"Eingehender Anruf", "", true},
		{"Mario ruft an", "", true},
	}
	for _, c := range casi {
		if g := EChiamata(c.titolo, c.testo); g != c.vuole {
			t.Errorf("EChiamata(%q, %q) = %v, voglio %v", c.titolo, c.testo, g, c.vuole)
		}
	}
}
