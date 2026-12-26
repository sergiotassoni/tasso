package main

import (
	"strings"
	"testing"
	"time"
)

// 331: mentre una modalità cambia (o Tasso si chiude) il giro dei giochi non tocca niente.
func TestGiro15GiocoNonDuranteCambio(t *testing.T) {
	prima := modoMano.Load()
	gameMu.Lock()
	a, n, m := gameActive, gameName, gameMissing
	gameActive, gameName, gameMissing = true, "x.exe", 5
	gameMu.Unlock()
	defer func() {
		modoMano.Store(prima)
		gameMu.Lock()
		gameActive, gameName, gameMissing = a, n, m
		gameMu.Unlock()
	}()
	modoCorsoMu.Lock()
	vecchio := modoCorso
	modoCorso = "film"
	modoCorsoMu.Unlock()
	defer func() {
		modoCorsoMu.Lock()
		modoCorso = vecchio
		modoCorsoMu.Unlock()
	}()
	gameTick()
	gameMu.Lock()
	defer gameMu.Unlock()
	if !gameActive || gameMissing != 5 {
		t.Errorf("il giro dei giochi è andato avanti: %v %d", gameActive, gameMissing)
	}
}

// 332: un interruttore cambiato dalla pagina aspetta chi sta riscrivendo le attività.
func TestGiro15AttivitaUnoAllaVolta(t *testing.T) {
	attivitaMu.Lock()
	fatto := make(chan bool, 1)
	if r := bgCall("sched", "", func() string { fatto <- true; return "ok" }); r == "busy" {
		attivitaMu.Unlock()
		t.Fatal("occupato")
	}
	select {
	case <-fatto:
		t.Error("non ha aspettato")
	case <-time.After(300 * time.Millisecond):
	}
	attivitaMu.Unlock()
	select {
	case <-fatto:
	case <-time.After(5 * time.Second):
		t.Error("mai partito")
	}
}

// 333: dieci minuti in tutto per aggiornamento, non a ogni controllo.
func TestGiro15AttesaUnaSola(t *testing.T) {
	v := pagScrivendo.Load()
	defer pagScrivendo.Store(v)
	pagScrivendo.Store(true)
	resta := 1
	t0 := time.Now()
	aspettaChiScrive(&resta)
	aspettaChiScrive(&resta)
	if d := time.Since(t0); resta != 0 || d > 1900*time.Millisecond {
		t.Errorf("resta %d, atteso %v", resta, d)
	}
}

// 334: gli script sanno se una modalità tiene le notifiche in pausa.
func TestGiro15NotifichePausaRiunione(t *testing.T) {
	setMu.Lock()
	m := settings.Mode
	setMu.Unlock()
	metti := func(x string) { setMu.Lock(); settings.Mode = x; setMu.Unlock() }
	defer metti(m)
	for x, si := range map[string]bool{"gaming": true, "fps": true, "film": true, "normale": false, "silenzioso": false, "": false} {
		metti(x)
		if modoSenzaNotifiche() != si {
			t.Errorf("%q: %v", x, !si)
		}
	}
	i, j := strings.Index(ofRiunioneFine, "if ($TassoNotifPausa)"), strings.Index(ofRiunioneFine, "{ $parz = $true }")
	if i < j || j < 0 {
		t.Error("la pausa va rimessa dopo il controllo delle notifiche")
	}
}
