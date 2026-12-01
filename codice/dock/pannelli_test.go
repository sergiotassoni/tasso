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
	want := []string{"discord", "mio:a1", "steam", "partita", "boost", "pulizia", "ottimizza", "audio", "libreria"}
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
	pz := PezziDi(b, false)
	if !pz["micro"] || !pz["stato"] || pz["appunti"] {
		t.Fatalf("pezzi: %v", pz)
	}
	if !PezziDi(Barra{Pannelli: []string{"appunti"}}, true)["appunti"] {
		t.Fatal("il pannello Testi copiati deve accendere gli appunti")
	}
}
