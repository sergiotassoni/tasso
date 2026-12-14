package dock

import (
	"math"
	"sync"
	"testing"
	"time"
)

// correzioni-7b, dai test di caccia-7 (C7-01): orologio del PC tornato indietro + pagina ricaricata.
// Con Azzera (goDockPronta) le misure della pagina nuova valgono tutte.
func TestOrologioIndietroDopoRicaricaC7(t *testing.T) {
	var o OrdineMisure
	vecchia := 1_800_000_000_000.0
	for _, st := range []string{"filo", "sbircia", "aperto"} {
		if !o.Vale(st, "su", "su", vecchia) {
			t.Fatal("prima misura")
		}
	}
	nuova := vecchia - 3600_000 + 500 // orologio indietro di 1 ora, poi cambio lingua
	// senza azzerare: rifiutata (il difetto)
	if o.Vale("filo", "su", "su", nuova) {
		t.Fatal("senza Azzera la misura più vecchia deve essere rifiutata (controllo del test)")
	}
	o.Azzera()
	rifiutate := 0
	for i := 0; i < 100; i++ {
		for _, st := range []string{"filo", "sbircia", "aperto"} {
			if !o.Vale(st, "su", "su", nuova+float64(i)*3000) {
				rifiutate++
			}
		}
	}
	if rifiutate > 0 {
		t.Errorf("dopo Azzera %d misure rifiutate su 300", rifiutate)
	}
	// l'ordine riprende a funzionare dopo l'azzeramento
	if o.Vale("filo", "su", "su", nuova) {
		t.Error("dopo Azzera una misura più vecchia dell'ultima deve tornare a essere rifiutata")
	}
}

func TestChiaveMisuraC7(t *testing.T) {
	for _, c := range [][3]string{{"filo", "su", "filo"}, {"filo", "giu", "filo"}, {"filo", "su-dx", "filo"},
		{"filo", "", "filo"}, {"filo", "dx", "filo|lato"}, {"aperto", "sx", "aperto|lato"}} {
		if g := ChiaveMisura(c[0], c[1]); g != c[2] {
			t.Errorf("ChiaveMisura(%q,%q)=%q, voluta %q", c[0], c[1], g, c[2])
		}
	}
}

// C7-02: replica del secondo freno di dockMisura (dock_finestra.go) con la chiave stato|verso, come nel
// codice corretto. Isola spostata alto <-> destra 6 volte in meno di 2 s: alla fine 68x194, non 172x194.
type simFreno struct {
	mis       map[string][2]float64
	anti      map[string]*Antiballo
	misN      int
	misDa     time.Time
	misFermo  time.Time
	misUltimo string
	pronta    time.Time
	finestra  [2]float64
}

func (d *simFreno) misura(larg, alt float64, stato, posto string, ora time.Time) {
	chiave := ChiaveMisura(stato, posto)
	if d.mis == nil {
		d.mis = map[string][2]float64{}
		d.anti = map[string]*Antiballo{}
	}
	if d.anti[chiave] == nil {
		d.anti[chiave] = &Antiballo{}
	}
	nuova := d.anti[chiave].Misura([2]float64{larg, alt}, ora)
	cambia := d.mis[stato] != nuova
	// come dkMisContaNelFreno(dk.mis[stato], chiave, dkMisUltimo, daPronta)
	conta := cambia && d.mis[stato] != [2]float64{} && chiave == d.misUltimo && ora.Sub(d.pronta) >= 3*time.Second
	if cambia && !conta && chiave != d.misUltimo {
		d.misN = 0
	}
	if cambia {
		d.misUltimo = chiave
	}
	if conta {
		if ora.Sub(d.misDa) > 2*time.Second {
			d.misDa, d.misN = ora, 0
		}
		d.misN++
		if d.misN > 4 {
			if p := d.mis[stato]; p[0] > nuova[0] || p[1] > nuova[1] {
				nuova = [2]float64{math.Max(p[0], nuova[0]), math.Max(p[1], nuova[1])}
			}
			if ora.Before(d.misFermo) || d.misN == 5 {
				if d.misN == 5 {
					d.misFermo = ora.Add(3 * time.Second)
				}
				cambia = d.mis[stato] != nuova
				if ora.Before(d.misFermo) && d.misN > 5 {
					cambia = false
				}
			}
		}
	}
	d.mis[stato] = nuova
	if cambia {
		d.finestra = nuova
	}
}

func TestFrenoPerVersoC7(t *testing.T) {
	h, v := [2]float64{172, 64}, [2]float64{68, 194}
	d := &simFreno{pronta: time.Unix(100, 0)}
	ora := time.Unix(110, 0)
	for _, p := range []string{"su", "dx", "su", "dx", "su", "dx"} {
		m := h
		if Verticale(p) {
			m = v
		}
		ora = ora.Add(350 * time.Millisecond)
		d.misura(m[0], m[1], "filo", p, ora)
		if d.finestra != m {
			t.Fatalf("posto %s: finestra %v, voluta %v", p, d.finestra, m)
		}
	}
	if d.mis["filo"] != v || d.misN != 0 {
		t.Errorf("isola a destra: mis %v (voluta %v), conto %d", d.mis["filo"], v, d.misN)
	}
	// il freno vero (stesso verso, misure che si alternano) scatta ancora
	d2 := &simFreno{pronta: time.Unix(100, 0)}
	ora = time.Unix(110, 0)
	a, b := [2]float64{68, 194}, [2]float64{68, 180}
	for i := 0; i < 8; i++ {
		m := a
		if i%2 == 1 {
			m = b
		}
		ora = ora.Add(200 * time.Millisecond)
		d2.misura(m[0], m[1], "filo", "dx", ora)
	}
	if d2.finestra != a {
		t.Errorf("ballo di lato: finestra %v, voluta la più grande %v", d2.finestra, a)
	}
}

// C7-03: le misure tenute da Vale si applicano nello stesso ordine, una alla volta, anche se la prima
// è lenta; quelle rifiutate non entrano in coda; Metti non aspetta il lavoro.
func TestCodaMisureOrdineC7(t *testing.T) {
	var o OrdineMisure
	var c CodaMisure
	var mu sync.Mutex
	var fatte []int
	var wg sync.WaitGroup
	insieme := 0
	maxInsieme := 0
	for i := 0; i < 200; i++ {
		i := i
		quando := float64(1000 + i)
		if i%7 == 3 {
			quando = 500 // vecchia: rifiutata
		}
		wg.Add(1)
		inizio := time.Now()
		ok := c.ValeEMetti(&o, "filo", "dx", "dx", quando, func() {
			defer wg.Done()
			mu.Lock()
			insieme++
			if insieme > maxInsieme {
				maxInsieme = insieme
			}
			mu.Unlock()
			if i == 0 {
				time.Sleep(30 * time.Millisecond) // il primo lavoro è lento
			}
			mu.Lock()
			fatte = append(fatte, i)
			insieme--
			mu.Unlock()
		})
		if time.Since(inizio) > 10*time.Millisecond {
			t.Errorf("ValeEMetti ha aspettato il lavoro")
		}
		if !ok {
			wg.Done()
			if i%7 != 3 {
				t.Fatalf("misura %d rifiutata", i)
			}
		} else if i%7 == 3 {
			t.Fatalf("misura vecchia %d tenuta", i)
		}
	}
	wg.Wait()
	for k := 1; k < len(fatte); k++ {
		if fatte[k] < fatte[k-1] {
			t.Fatalf("ordine rotto: %v", fatte)
		}
	}
	if maxInsieme != 1 {
		t.Errorf("lavori insieme: %d (voluto 1)", maxInsieme)
	}
	// un lavoro che cade non ferma la coda
	done := make(chan bool, 1)
	c.ValeEMetti(&o, "filo", "dx", "dx", 5000, func() { panic("prova") })
	c.ValeEMetti(&o, "filo", "dx", "dx", 5001, func() { done <- true })
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("la coda si è fermata dopo un lavoro caduto")
	}
}

// caccia-7 D: misure uguali ripetute, stessa ora, angoli, NaN.
func TestOrdineMisureVarieC7(t *testing.T) {
	var o OrdineMisure
	for i := 0; i < 1000; i++ {
		if !o.Vale("filo", "dx", "sx", 5000) {
			t.Fatal("stessa ora ripetuta deve valere")
		}
	}
	if !o.Vale("filo", "giu-sx", "su-dx", 5001) || o.Vale("filo", "giu", "sx", 5002) {
		t.Fatal("angoli = orizzontale")
	}
	if o.Vale("filo", "sx", "sx", 4000) {
		t.Fatal("vecchia")
	}
	_ = o.Vale("filo", "su", "su", math.NaN())
	if !o.Vale("filo", "su", "su", 6000) {
		t.Error("dopo un NaN le misure normali devono valere ancora")
	}
}
