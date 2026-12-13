package aspettagioco

import "testing"

// Giro 10 (G10-06): la finestra davanti vale come gioco solo se è grande, visibile e non ridotta.
func TestG10DavantiGrande(t *testing.T) {
	casi := []struct {
		nome string
		f    Finestra
		ok   bool
	}{
		{"gioco a schermo intero", Finestra{Visibile: true, W: 1920, H: 1080}, true},
		{"gioco in finestra 1280x720", Finestra{Visibile: true, W: 1280, H: 720}, true},
		{"proprio sul bordo 640x400", Finestra{Visibile: true, W: 640, H: 400}, true},
		{"finestrella d'appoggio 400x300", Finestra{Visibile: true, W: 400, H: 300}, false},
		{"larga ma bassa 1920x120 (barra, overlay)", Finestra{Visibile: true, W: 1920, H: 120}, false},
		{"alta ma stretta 300x1000", Finestra{Visibile: true, W: 300, H: 1000}, false},
		{"639x400", Finestra{Visibile: true, W: 639, H: 400}, false},
		{"640x399", Finestra{Visibile: true, W: 640, H: 399}, false},
		{"grande ma nascosta", Finestra{Visibile: false, W: 1920, H: 1080}, false},
		{"ridotta a icona", Finestra{Visibile: true, Icona: true}, false},
		{"misure negative (finestra fuori schermo)", Finestra{Visibile: true, W: -1920, H: -1080}, false},
		{"niente finestra", Finestra{}, false},
	}
	for _, c := range casi {
		if got := DavantiGrande(c.f); got != c.ok {
			t.Errorf("%s: %v, atteso %v", c.nome, got, c.ok)
		}
	}
	// la stessa misura di runningGame (prima scritta 640, 400 a mano in extras.go)
	if MinW != 640 || MinH != 400 {
		t.Fatalf("MinW/MinH cambiati: %d x %d", MinW, MinH)
	}
}
