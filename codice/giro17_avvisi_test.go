package main

import "testing"

func TestTitoloSenzaMittente(t *testing.T) {
	for _, s := range []string{"You may have new messages", "Potresti avere nuovi messaggi", "  YOU MAY HAVE NEW MESSAGES "} {
		if !titoloSenzaMittente(s) {
			t.Errorf("%q dovrebbe essere senza mittente", s)
		}
	}
	for _, s := range []string{"Mamma", "Lavoro 🏢", "Gruppo calcetto", ""} {
		if titoloSenzaMittente(s) {
			t.Errorf("%q è una chat vera", s)
		}
	}
}
