package dock

import (
	"reflect"
	"testing"
)

func idDi(l []Uscita) []string {
	out := []string{}
	for _, u := range l {
		out = append(out, u.ID)
	}
	return out
}

// Il caso di Sergio (17/12): i due monitor HDMI/DP ci sono a una lettura sì e a una no.
func TestUsciteStabiliMonitorCheVannoEVengono(t *testing.T) {
	var s UsciteStabili
	quattro := []Uscita{{ID: "spdif"}, {ID: "astroA"}, {ID: "astro", Pred: true}, {ID: "hyperx"}}
	sei := []Uscita{{ID: "spdif"}, {ID: "astroA"}, {ID: "u28"}, {ID: "msi"}, {ID: "astro", Pred: true}, {ID: "hyperx"}}
	prima := idDi(s.Aggiorna(sei))
	for i := 0; i < 20; i++ {
		l := quattro
		if i%2 == 1 {
			l = sei
		}
		got := idDi(s.Aggiorna(l))
		if !reflect.DeepEqual(got, prima) {
			t.Fatalf("giro %d: l'elenco cambia %v -> %v", i, prima, got)
		}
	}
}

func TestUsciteStabiliOrdineFisso(t *testing.T) {
	var s UsciteStabili
	s.Aggiorna([]Uscita{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	got := idDi(s.Aggiorna([]Uscita{{ID: "c"}, {ID: "a"}, {ID: "b"}}))
	if !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("ordine cambiato: %v", got)
	}
}

func TestUsciteStabiliNuovaSubitoTolta3Giri(t *testing.T) {
	var s UsciteStabili
	s.Aggiorna([]Uscita{{ID: "casse", Pred: true}, {ID: "monitor"}})
	got := s.Aggiorna([]Uscita{{ID: "casse"}, {ID: "monitor"}, {ID: "cuffie", Pred: true}})
	if !reflect.DeepEqual(idDi(got), []string{"casse", "monitor", "cuffie"}) || !got[2].Pred || got[0].Pred {
		t.Fatalf("cuffie nuove non subito o spunta sbagliata: %+v", got)
	}
	for i := 1; i < GiriPrimaDiTogliere; i++ {
		got = s.Aggiorna([]Uscita{{ID: "casse", Pred: true}, {ID: "cuffie"}})
		if len(got) != 3 {
			t.Fatalf("giro %d senza monitor: tolto troppo presto %v", i, idDi(got))
		}
		if got[1].Pred {
			t.Fatalf("un'uscita assente non può essere quella di adesso")
		}
	}
	got = s.Aggiorna([]Uscita{{ID: "casse", Pred: true}, {ID: "cuffie"}})
	if !reflect.DeepEqual(idDi(got), []string{"casse", "cuffie"}) {
		t.Fatalf("dopo %d giri il monitor doveva sparire: %v", GiriPrimaDiTogliere, idDi(got))
	}
	// torna: in fondo, senza spostare le altre
	got = s.Aggiorna([]Uscita{{ID: "monitor"}, {ID: "casse", Pred: true}, {ID: "cuffie"}})
	if !reflect.DeepEqual(idDi(got), []string{"casse", "cuffie", "monitor"}) {
		t.Fatalf("ritorno: %v", idDi(got))
	}
}

func TestUsciteStabiliDoppiEVuoti(t *testing.T) {
	var s UsciteStabili
	got := s.Aggiorna([]Uscita{{ID: ""}, {ID: "a"}, {ID: "a"}})
	if !reflect.DeepEqual(idDi(got), []string{"a"}) {
		t.Fatalf("%v", idDi(got))
	}
}
