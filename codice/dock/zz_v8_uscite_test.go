package dock

import "testing"

// H05 (3.3.3): un'uscita tenuta dall'elenco stabile ma assente dall'ultima lettura è segnata Assente.
func TestUsciteAssentiSegnateV8(t *testing.T) {
	var s UsciteStabili
	s.Aggiorna([]Uscita{{ID: "casse", Pred: true}, {ID: "monitor"}})
	got := s.Aggiorna([]Uscita{{ID: "casse", Pred: true}})
	if len(got) != 2 || got[0].Assente || !got[1].Assente {
		t.Fatalf("atteso monitor assente e casse presente: %+v", got)
	}
	got = s.Aggiorna([]Uscita{{ID: "casse", Pred: true}, {ID: "monitor"}})
	if got[1].Assente {
		t.Fatalf("il monitor è tornato: non deve essere assente: %+v", got)
	}
}
