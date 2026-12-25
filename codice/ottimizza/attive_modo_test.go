package ottimizza

import "testing"

func TestAttiveIn(t *testing.T) {
	in := func(l []Modifica, id string) bool {
		for _, m := range l {
			if m.ID == id {
				return true
			}
		}
		return false
	}
	g, u := Elenco(ModoGioco), Elenco(ModoUfficio)
	st := &Stato{}
	soloG, soloU, comuni := 0, 0, 0
	for _, m := range g {
		st.Voci = append(st.Voci, Voce{ID: m.ID, Stato: VoceFatta})
		if in(u, m.ID) {
			comuni++
		} else {
			soloG++
		}
	}
	for _, m := range u {
		if !in(g, m.ID) {
			soloU++
			st.Voci = append(st.Voci, Voce{ID: m.ID, Stato: VoceFatta})
		}
	}
	if soloG == 0 || comuni == 0 {
		t.Fatalf("elenchi cambiati: solo Gaming %d, comuni %d", soloG, comuni)
	}
	if n := st.AttiveIn(ModoGioco); n != soloG+comuni {
		t.Errorf("Gaming: %d, volevo %d", n, soloG+comuni)
	}
	if n := st.AttiveIn(ModoUfficio); n != soloU+comuni {
		t.Errorf("Ufficio: %d, volevo %d", n, soloU+comuni)
	}
	t.Logf("solo Gaming %d, solo Ufficio %d, comuni %d", soloG, soloU, comuni)
}
