package erroriregistro

import "testing"

func TestLimitePerPunto(t *testing.T) {
	var c Conta
	scritti, avvisi := 0, 0
	for i := 0; i < 10000; i++ { // un errore ogni 2 s per 5 ore e mezzo
		switch c.Decidi("dock-loop", 1000) {
		case Scrivi:
			scritti++
		case Avvisa:
			avvisi++
		}
	}
	if scritti != MaxPerPunto || avvisi != 1 {
		t.Fatalf("scritti %d, avvisi %d: voglio %d e 1", scritti, avvisi, MaxPerPunto)
	}
	if c.Decidi("altro-punto", 1000) != Scrivi {
		t.Fatal("un errore in un altro punto non si scrive più")
	}
	if c.Decidi("nuovo", MaxByte+1) != Niente {
		t.Fatal("file oltre il limite: si scrive ancora")
	}
}
