package telecomando

import "testing"

// sorpresa S-04: la risposta segue la scelta fatta prima del comando, qualunque cosa succeda dopo.
func TestEsitoBoost(t *testing.T) {
	casi := []struct {
		r      string
		spegne bool
		vuole  string
	}{
		{"ok", false, "accende"}, {"ok", true, "spegne"}, {"busy", false, "busy"}, {"busy", true, "busy"},
		{"In modalità Ufficio il Boost è spento.", false, "In modalità Ufficio il Boost è spento."},
	}
	for _, c := range casi {
		if g := EsitoBoost(c.r, c.spegne); g != c.vuole {
			t.Errorf("EsitoBoost(%q, %v) = %q, volevo %q", c.r, c.spegne, g, c.vuole)
		}
	}
	// la corsa del collaudo: Boost spento, il comando lo accende e un'altra goroutine mette On = true
	// subito. Prima la risposta rileggeva lo stato DOPO e diceva "Boost spento"; ora no.
	on := false
	leggi := func() bool { return on }
	cambia := func() (string, bool) {
		spegne := leggi()
		on = !spegne // l'altra goroutine è già arrivata
		return "ok", spegne
	}
	if g := EsitoBoost(cambia()); g != "accende" {
		t.Errorf("Boost spento → comando: risposta %q, volevo accende", g)
	}
	if g := EsitoBoost(cambia()); g != "spegne" {
		t.Errorf("Boost acceso → comando: risposta %q, volevo spegne", g)
	}
}
