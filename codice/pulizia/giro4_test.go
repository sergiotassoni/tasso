package pulizia

import "testing"

// giro 4 (G4-02): una sottocartella che non si apre o non si toglie è contata fra quelle lasciate,
// così lo script non dice "svuotata" quando è rimasta.
func TestG4CartellaLasciata(t *testing.T) {
	casi := []struct {
		nome                                    string
		profonda, aperta, vecchia, tolta, fermo bool
		dentro                                  int
		voglio                                  int
	}{
		{"tolta", false, true, true, true, false, 0, 0},
		{"vuota tolta anche se l'elenco non si apriva", false, false, true, true, false, 0, 0},
		{"elenco negato (icacls deny RD)", false, false, true, false, false, 0, 1},
		{"elenco negato, cartella nuova", false, false, false, false, false, 0, 1},
		{"oltre 256 livelli", true, false, false, false, false, 0, 1},
		{"svuotata ma Windows non la toglie", false, true, true, false, false, 0, 1},
		{"dentro è rimasto un file già contato", false, true, true, false, false, 1, 0},
		{"dentro un file protetto già contato", false, true, true, false, false, 3, 0},
		{"creata da poco: resta apposta", false, true, false, false, false, 0, 0},
		{"fermato per il tempo", false, false, true, false, true, 0, 0},
		{"fermato, troppo profonda", true, false, false, false, true, 0, 0},
	}
	for _, c := range casi {
		if g := CartellaLasciata(c.profonda, c.aperta, c.vecchia, c.tolta, c.dentro, c.fermo); g != c.voglio {
			t.Errorf("%s: %d, volevo %d", c.nome, g, c.voglio)
		}
	}
}
