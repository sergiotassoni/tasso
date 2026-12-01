package dock

import "testing"

func TestPannelliNormalizza(t *testing.T) {
	b := Barra{
		Pannelli: []string{"discord", "discord", "nonEsiste", "mio:a1", "mio:zz", "steam", "partita", "boost", "pulizia", "ottimizza", "audio", "libreria", "widget"},
		MieiPannelli: []PannelloMio{
			{ID: "a1", Nome: "  Il mio  ", Pezzi: []string{"micro", "stato", "micro", "rm -rf"}},
			{ID: "a1", Nome: "doppio"},
			{ID: "../x", Nome: "cattivo"},
		},
	}
	b = normalizzaBarra(b, false)
	if len(b.MieiPannelli) != 1 || b.MieiPannelli[0].Nome != "Il mio" || len(b.MieiPannelli[0].Pezzi) != 2 {
		t.Fatalf("miei: %+v", b.MieiPannelli)
	}
	// "libreria" (nome vecchio) diventa "steam", che c'è già: resta una volta sola
	want := []string{"discord", "mio:a1", "steam", "partita", "boost", "pulizia", "ottimizza", "audio", "widget"}
	if len(b.Pannelli) != len(want) {
		t.Fatalf("pannelli: %v", b.Pannelli)
	}
	for i := range want {
		if b.Pannelli[i] != want[i] {
			t.Fatalf("pannelli: %v", b.Pannelli)
		}
	}
	if len(PannelliGaming) != MaxPannelli {
		t.Fatalf("i pannelli di base di Gaming devono essere 9")
	}
	if len(PannelliUfficio) != MaxPannelli {
		t.Fatalf("i pannelli di base di Ufficio devono essere 9")
	}
	for _, l := range [][]string{AltriGaming, AltriUfficio} {
		for _, k := range l {
			if !PannelloValido(k) {
				t.Fatalf("pannello %q", k)
			}
		}
	}
	if !PezziDi(Barra{}, false)["energia"] {
		t.Fatal("Energia è fra i pannelli di base")
	}
	if b2 := normalizzaBarra(Barra{Pannelli: []string{"libreria"}}, false); len(b2.Pannelli) != 1 || b2.Pannelli[0] != "steam" {
		t.Fatalf("libreria -> steam: %v", b2.Pannelli)
	}
	pz := PezziDi(b, false)
	if !pz["micro"] || !pz["stato"] || pz["appunti"] {
		t.Fatalf("pezzi: %v", pz)
	}
	if !PezziDi(Barra{Pannelli: []string{"appunti"}}, true)["appunti"] {
		t.Fatal("il pannello Testi copiati deve accendere gli appunti")
	}
}
