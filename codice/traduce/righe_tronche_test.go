package traduce

import (
	"testing"
	"time"
)

// banco video (r7): un cartello su due righe tutte maiuscole veniva tradotto a pezzi
// ("WEAR YOUR" -> "INDOSSA IL TUO", "RESPIRATOR" -> "RESPIRATORE").
func TestCartelloSuDueRighe(t *testing.T) {
	r1 := rigaParole(300, 20, "WEAR", 600.0, 60.0, "YOUR", 668.0, 62.0)
	r2 := rigaParole(326, 20, "RESPIRATOR", 580.0, 170.0)
	bl := blocchiLetti(nil, []RigaOCR{r1, r2}, 1, nil, time.Now())
	if len(bl) != 1 || bl[0].Testo != "WEAR YOUR RESPIRATOR" {
		t.Fatalf("cartello non unito: %q", chiaviBlocchi(bl))
	}
	// un menu centrato tutto maiuscolo resta diviso (nessuna riga finisce con "the", "your"...)
	m := blocchiLetti(nil, []RigaOCR{rigaParole(400, 20, "NEW", 600.0, 40.0, "GAME", 646.0, 50.0),
		rigaParole(428, 20, "OPTIONS", 610.0, 76.0), rigaParole(456, 20, "QUIT", 625.0, 44.0)}, 1, nil, time.Now())
	if len(m) != 3 {
		t.Errorf("menu unito: %q", chiaviBlocchi(m))
	}
	// la riga sotto con l'etichetta è una voce nuova
	e := blocchiLetti(nil, []RigaOCR{rigaParole(400, 18, "Talk", 100.0, 40.0, "to", 144.0, 16.0, "the", 164.0, 28.0),
		rigaParole(424, 18, "Objective:", 100.0, 80.0, "Find", 184.0, 34.0, "Mia", 222.0, 28.0)}, 1, nil, time.Now())
	if len(e) != 2 {
		t.Errorf("etichetta unita alla riga sopra: %q", chiaviBlocchi(e))
	}
}

func TestFraseTroncataCorteEParagrafi(t *testing.T) {
	for _, b := range []Blocco{
		{Testo: "Follow the", Righe: 1},
		{Testo: "WEAR YOUR", Righe: 1},
		{Testo: "Sorry about that, sir. I'm heading to the basement to get the", Righe: 2},
	} {
		if fraseTroncata(b) == "" {
			t.Errorf("%q (%d righe) non presa per troncata", b.Testo, b.Righe)
		}
	}
	for _, b := range []Blocco{
		{Testo: "Sign in", Righe: 1}, {Testo: "Hold on", Righe: 1}, {Testo: "Press A", Righe: 1}, {Testo: "PRESS A", Righe: 1},
		{Testo: "Plan A", Righe: 1}, {Testo: "Options", Righe: 1}, {Testo: "Go to the", Righe: 1, Affid: letturaCatalog},
		{Testo: "The bridge collapsed years ago. You'll need another way across.", Righe: 2},
		{Testo: "It's just one foot in front of the other. Come on", Righe: 2},
	} {
		if m := fraseTroncata(b); m != "" {
			t.Errorf("%q (%d righe) presa per troncata", b.Testo, b.Righe)
		}
	}
}
