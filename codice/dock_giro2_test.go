//go:build amd64

package main

import (
	"testing"
	"time"
)

// Correttore giro 2 (contrario-29): con "Tasso è spento" non escono gli avvisi automatici; restano
// i promemoria e le risposte a quello che hai fatto tu.
func TestAvvisiConTassoSpento(t *testing.T) {
	for _, c := range []string{"pausa", "caldo", "riepilogo", "agenda", "batteria"} {
		if !dockAvvisoAutomatico(c) {
			t.Errorf("%q deve essere un avviso automatico (spento con Tasso spento)", c)
		}
	}
	for _, c := range []string{"promemoria", "foto", "clip", "pulizia", "pomodoro"} {
		if dockAvvisoAutomatico(c) {
			t.Errorf("%q non è un avviso automatico: resta anche con Tasso spento", c)
		}
	}
}

// Correttore giro 2 (contrario-17): la lista dei browser installati si rilegge al massimo una volta al
// minuto, ma il confronto con le app già nell'isola vale subito.
func TestBrowserProntiDallaCache(t *testing.T) {
	dkProntiMu.Lock()
	vecchi, vecchiT := dkBrowserCache, dkBrowserT
	dkBrowserCache = []dkTrovato{{id: "x", nome: "Prova", percorso: `C:\Prova\prova.exe`}}
	dkBrowserT = time.Now()
	dkProntiMu.Unlock()
	defer func() { dkProntiMu.Lock(); dkBrowserCache, dkBrowserT = vecchi, vecchiT; dkProntiMu.Unlock() }()
	if l := dockBrowserPronti([]string{`c:\prova\PROVA.exe`}); len(l) != 0 {
		t.Fatalf("browser già nell'isola ancora proposto: %v", l)
	}
}
