package main

import "testing"

// L'isola mostra al massimo 6 offerte, le più scontate, alternando i negozi; niente senza prezzo.
func TestOffertePerIsola(t *testing.T) {
	var l []giocoNegozio
	for i := 0; i < 8; i++ {
		l = append(l, giocoNegozio{ID: "s" + string(rune('a'+i)), Negozio: "Steam", Sconto: 10 + i*10, Prezzo: "1 €"})
	}
	l = append(l, giocoNegozio{ID: "g1", Negozio: "GOG", Sconto: 50, Prezzo: "2 €"}, giocoNegozio{ID: "g2", Negozio: "GOG", Sconto: 90, Prezzo: ""})
	o := offertePerIsola(l)
	if len(o) != 6 {
		t.Fatalf("attese 6, sono %d", len(o))
	}
	if o[0].Negozio != "GOG" || o[0].ID != "g1" || o[1].Sconto != 80 {
		t.Fatalf("ordine sbagliato: %+v", o[:2])
	}
	for _, x := range o {
		if x.Prezzo == "" {
			t.Fatalf("offerta senza prezzo: %+v", x)
		}
	}
}
