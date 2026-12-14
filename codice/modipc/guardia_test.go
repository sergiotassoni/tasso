package modipc

import (
	"sync"
	"sync/atomic"
	"testing"
)

// correzioni-4 (BUG-C4-01, U4-O3): riunione che cambia e script di una modalità mai insieme.
func TestGuardiaRiunioneModalita(t *testing.T) {
	var g Guardia
	if !g.ModoInizia() {
		t.Fatal("senza riunione la modalità deve partire")
	}
	if g.RiunioneInizia() {
		t.Error("la riunione non deve partire mentre una modalità cambia")
	}
	g.ModoFine()
	if !g.RiunioneInizia() || !g.Riunione() {
		t.Fatal("finita la modalità la riunione deve poter partire")
	}
	if g.ModoInizia() {
		t.Error("una modalità non deve partire mentre la riunione cambia")
	}
	if g.RiunioneInizia() {
		t.Error("due cambi della riunione insieme")
	}
	g.RiunioneFine()
	if g.Riunione() || !g.ModoInizia() {
		t.Error("finita la riunione la modalità deve partire")
	}
	g.ModoFine()
	g.ModoFine() // in più: non va sotto zero
	if !g.RiunioneInizia() {
		t.Error("contatore delle modalità sbagliato")
	}
	g.RiunioneFine()
}

// Tante modalità e riunioni insieme (anche con -race): mai una riunione con una modalità in corso.
func TestGuardiaRiunioneModalitaInsieme(t *testing.T) {
	var g Guardia
	var modi, riun, male atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 2000; j++ {
				if g.ModoInizia() {
					modi.Add(1)
					if riun.Load() > 0 {
						male.Add(1)
					}
					modi.Add(-1)
					g.ModoFine()
				}
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 2000; j++ {
				if g.RiunioneInizia() {
					riun.Add(1)
					if modi.Load() > 0 || riun.Load() > 1 {
						male.Add(1)
					}
					riun.Add(-1)
					g.RiunioneFine()
				}
			}
		}()
	}
	wg.Wait()
	if male.Load() != 0 {
		t.Errorf("riunione e modalità insieme %d volte", male.Load())
	}
}

// correzioni-5 (SB5-01): "Spegni del tutto il PC" vede la riunione che cambia e la modalità in corso.
func TestGuardiaOccupata(t *testing.T) {
	var g Guardia
	if g.Occupata() {
		t.Fatal("libera all'inizio")
	}
	g.ModoInizia()
	if !g.Occupata() {
		t.Error("modalità in corso: occupata")
	}
	g.ModoFine()
	if g.Occupata() {
		t.Error("modalità finita: libera")
	}
	g.RiunioneInizia()
	if !g.Occupata() {
		t.Error("riunione che cambia: occupata")
	}
	g.RiunioneFine()
	if g.Occupata() {
		t.Error("riunione finita: libera")
	}
}
