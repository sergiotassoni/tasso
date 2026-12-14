package main

import (
	"strings"
	"testing"
)

// Giro 13 (G13-01): la domanda "Ti piace Tasso?" non deve dipendere dal fatto che lo stato del Boost
// sia già stato letto (bState non nil), ma solo dal Boost acceso davvero (a mano o in una partita).
func TestG13VotoConBoostSpento(t *testing.T) {
	bMu.Lock()
	vecchio, vecchioGioco := bState, bGame
	bState, bGame = &boostState{History: map[string][]*fpsResult{}}, "" // stato letto, Boost SPENTO
	bMu.Unlock()
	defer func() {
		bMu.Lock()
		bState, bGame = vecchio, vecchioGioco
		bMu.Unlock()
	}()
	if boostAccesoAdesso() {
		t.Fatal("Boost spento ma visto come acceso: la domanda del voto non comparirebbe mai")
	}
	bMu.Lock()
	bState.On = true
	bMu.Unlock()
	if !boostAccesoAdesso() {
		t.Fatal("Boost acceso a mano non visto")
	}
	bMu.Lock()
	bState.On, bGame = false, "Gioco"
	bMu.Unlock()
	if !boostAccesoAdesso() {
		t.Fatal("Boost automatico durante una partita non visto")
	}
	f := g5funzione(t, g5leggi(t, "voto.go"), "votoDaMostrare")
	if !strings.Contains(f, "boostAccesoAdesso()") {
		t.Error("votoDaMostrare: deve guardare il Boost acceso davvero (boostAccesoAdesso)")
	}
	// caccia ai fratelli: "bState != nil" non vuol dire "Boost acceso" in nessun posto
	for _, n := range []string{"voto.go", "caffe.go", "modi_pc.go", "dock_dati.go", "telecomando_windows.go", "tray.go"} {
		if strings.Contains(g5leggi(t, n), "bState != nil ||") {
			t.Errorf("%s: \"bState != nil\" usato come Boost acceso", n)
		}
	}
}
