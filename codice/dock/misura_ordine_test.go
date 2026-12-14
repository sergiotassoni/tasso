package dock

import (
	"testing"
	"time"
)

// correzioni-6: isola di lato "tagliata": la misura orizzontale arrivata per ultima non vale più.
func TestOrdineMisureC6(t *testing.T) {
	var o OrdineMisure
	// di lato: prima arriva la misura di lato (più nuova), poi quella orizzontale (più vecchia)
	if !o.Vale("filo", "dx", "dx", 2000) {
		t.Fatal("la misura di lato deve valere")
	}
	if o.Vale("filo", "su", "dx", 1000) {
		t.Fatal("misura orizzontale con l'isola di lato: non deve valere")
	}
	if o.Vale("filo", "dx", "dx", 1500) {
		t.Fatal("misura più vecchia arrivata dopo: non deve valere")
	}
	if !o.Vale("filo", "dx", "dx", 2500) || !o.Vale("filo", "sx", "dx", 2600) {
		t.Fatal("misure nuove di lato (anche sx/dx) devono valere")
	}
	if !o.Vale("aperto", "dx", "dx", 100) {
		t.Fatal("ogni stato ha il suo ordine")
	}
	if !o.Vale("filo", "", "dx", 0) {
		t.Fatal("pagina senza posto e ora: si tiene come prima")
	}
	// trascinata in alto: le misure di lato rimaste in viaggio non valgono
	if o.Vale("filo", "dx", "su", 3000) || !o.Vale("filo", "su", "su", 3100) || !o.Vale("filo", "giu", "", 3200) {
		t.Fatal("verso sbagliato dopo il cambio di posto")
	}
}

// correzioni-6: come fa dockMisura (ordine + antiballo per stato e verso): con l'isola di lato, in qualunque ordine
// arrivino la misura orizzontale dell'avvio (172x64) e quella di lato (68x194), la finestra resta 68x194;
// passando poi in alto e di nuovo di lato, ogni verso tiene la sua misura.
func TestOrdineAntiballoVersiC6(t *testing.T) {
	type mis struct {
		m      [2]float64
		posto  string
		quando float64
	}
	h, v := mis{[2]float64{172, 64}, "su", 1000}, mis{[2]float64{68, 194}, "dx", 1001}
	for _, ord := range [][]mis{{h, v}, {v, h}} {
		var o OrdineMisure
		freni := map[string]*Antiballo{}
		finestra := [2]float64{}
		ora := time.Unix(100, 0)
		manda := func(x mis, postoOra string) {
			if !o.Vale("filo", x.posto, postoOra, x.quando) {
				return
			}
			k := "filo"
			if Verticale(postoOra) {
				k += "|lato"
			}
			if freni[k] == nil {
				freni[k] = &Antiballo{}
			}
			ora = ora.Add(100 * time.Millisecond)
			finestra = freni[k].Misura(x.m, ora)
		}
		for _, x := range ord {
			manda(x, "dx")
		}
		if finestra != v.m {
			t.Fatalf("ordine %v: finestra %v, voluta %v", ord, finestra, v.m)
		}
		// lato → alto → lato, avanti e indietro veloce (ogni volta la pagina rimisura)
		for i := 0; i < 3; i++ {
			manda(mis{h.m, "su", 2000 + float64(i*10)}, "su")
			if finestra != h.m {
				t.Fatalf("in alto: finestra %v", finestra)
			}
			manda(mis{v.m, "dx", 2005 + float64(i*10)}, "dx")
			if finestra != v.m {
				t.Fatalf("di lato: finestra %v", finestra)
			}
		}
	}
}
