package dock

import "testing"

func TestEGruppo(t *testing.T) {
	casi := []struct {
		app, titolo, testo string
		vuole              bool
	}{
		{"whatsapp", "Mamma", "A che ora torni?", false},
		{"whatsapp", "Calcetto del giovedì", "Luca: ci sei stasera?", true},
		{"whatsapp", "Luca @ Calcetto", "ci sei?", true},
		{"telegram", "Giulia", "Foto", false},
		{"telegram", "Famiglia", "Papà Rossi: arrivo", true},
		{"telegram", "Giulia", "Giulia: ciao", false},
		{"discord", "Marco", "entri in vocale?", false},
		{"discord", "Marco (#generale, Server Amici)", "ciao", true},
		{"steam", "Amico", "Luca: ciao", false},
		{"whatsapp", "Mamma", "", false},
	}
	for _, c := range casi {
		if g := EGruppo(c.app, c.titolo, c.testo); g != c.vuole {
			t.Errorf("EGruppo(%q, %q, %q) = %v, voglio %v", c.app, c.titolo, c.testo, g, c.vuole)
		}
	}
}
