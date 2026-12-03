//go:build amd64

package main

import (
	"testing"

	"tasso/dock"
)

// Correttore isola (contrario-28, 13): lo schermo scelto si trova per nome anche se cambia il
// principale o l'ordine; se quel nome non c'è più, il principale (mai "un altro numero 2").
func TestSchermoSceltoPerNome(t *testing.T) {
	sc := []dkSchermo{
		{nome: `\\.\DISPLAY3`, princ: true, tutto: dock.Rett{L: 0, T: 0, R: 3840, B: 2160}},
		{nome: `\\.\DISPLAY1`, tutto: dock.Rett{L: -2560, T: 0, R: 0, B: 1440}},
		{nome: `\\.\DISPLAY2`, tutto: dock.Rett{L: -2560, T: 1440, R: 0, B: 2160}},
	}
	ordinaSchermi(sc)
	if sc[0].nome != `\\.\DISPLAY3` || sc[1].nome != `\\.\DISPLAY1` || sc[2].nome != `\\.\DISPLAY2` {
		t.Fatalf("ordine: %v %v %v", sc[0].nome, sc[1].nome, sc[2].nome)
	}
	if s := schermoScelto(sc, 2, `\\.\display1`); s.nome != `\\.\DISPLAY1` {
		t.Fatalf("per nome (il numero 2 è un altro schermo): %v", s.nome)
	}
	if s := schermoScelto(sc, 2, `\\.\DISPLAY9`); !s.princ {
		t.Fatalf("schermo staccato: deve andare sul principale, non su %v", s.nome)
	}
	if s := schermoScelto(sc, 2, ""); s.nome != `\\.\DISPLAY2` {
		t.Fatalf("senza nome (versione vecchia) vale il numero: %v", s.nome)
	}
}

// contrario-25: un microfono staccato proprio adesso non è un errore.
func TestMicSparito(t *testing.T) {
	for _, hr := range []uintptr{0x88890004, 0x80070490} {
		if !micSparito(hr) {
			t.Errorf("0x%08X deve contare come microfono staccato", hr)
		}
	}
	if micSparito(0x80070005) {
		t.Error("accesso negato non è un microfono staccato")
	}
}
