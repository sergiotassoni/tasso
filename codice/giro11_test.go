package main

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func impostazioniOra() Settings {
	setMu.Lock()
	defer setMu.Unlock()
	return settings
}

// conBoostVuoto: boost.json e impostazioni in una cartella vuota.
func conBoostVuoto(t *testing.T, acceso bool) *boostState {
	t.Helper()
	appPrima := appDir
	appDir = t.TempDir()
	bMu.Lock()
	stPrima := bState
	bState = nil
	s := loadBoost()
	s.On = acceso
	bMu.Unlock()
	t.Cleanup(func() { bMu.Lock(); bState = stPrima; bMu.Unlock(); appDir = appPrima })
	return s
}

// 312: finita la partita con il Boost acceso, Gaming resta e la modalità di prima passa al Boost.
func TestGiro11FinePartitaConBoost(t *testing.T) {
	s := conBoostVuoto(t, true)
	for _, cur := range []string{"gaming", "fps"} {
		conSettings(t, func(x *Settings) { x.Mode, x.ModeBeforeGame, x.GameTarget = cur, "normale", cur })
		bMu.Lock()
		s.PrevMode = ""
		bMu.Unlock()
		endGameMode()
		x := impostazioniOra()
		bMu.Lock()
		prev := s.PrevMode
		bMu.Unlock()
		if prev != "normale" || x.Mode != cur || x.ModeBeforeGame != "" || modoGiocoAvvii.Load() != 0 {
			t.Errorf("%s: %q %q %q", cur, prev, x.Mode, x.ModeBeforeGame)
		}
		if (x.GameTarget == "fps") != (cur == "fps") {
			t.Errorf("%s: GameTarget %q", cur, x.GameTarget)
		}
	}
	// 338: il Boost ha già una sua modalità di prima: la tiene, Gaming resta
	bMu.Lock()
	s.PrevMode = "film"
	bMu.Unlock()
	if !boostTieneModo("normale", "gaming") || s.PrevMode != "film" {
		t.Error("PrevMode c'è già:", s.PrevMode)
	}
	// spento: la rimette chi chiama
	bMu.Lock()
	s.On, s.PrevMode = false, ""
	bMu.Unlock()
	if boostTieneModo("normale", "gaming") {
		t.Error("Boost spento")
	}
	time.Sleep(300 * time.Millisecond)
}

// 315: mentre scegli una modalità a mano, la fine della partita non rimette quella di prima.
func TestGiro11ModalitaAMano(t *testing.T) {
	conBoostVuoto(t, false)
	conSettings(t, func(x *Settings) { x.Mode, x.ModeBeforeGame, x.GameTarget = "gaming", "normale", "gaming" })
	modoCorsoMu.Lock()
	modoCorso = "film"
	modoCorsoMu.Unlock()
	defer func() { modoCorsoMu.Lock(); modoCorso = ""; modoCorsoMu.Unlock() }()
	endGameMode()
	if x := impostazioniOra(); modoGiocoAvvii.Load() != 0 || x.ModeBeforeGame != "normale" {
		t.Error("non doveva partire niente:", modoGiocoAvvii.Load(), x.ModeBeforeGame)
	}
}

// 311 e 313: chiudendo Tasso la guardia non rispegne i fumetti; la foto di com'era li ha accesi.
func TestGiro11Notifiche(t *testing.T) {
	appPrima := appDir
	appDir = t.TempDir()
	v0, ok0 := regDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
	defer func() {
		chiusuraPartita.Store(false)
		if ok0 {
			_ = setDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled", v0)
		} else {
			regDel(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled")
		}
		appDir = appPrima
	}()
	conSettings(t, func(s *Settings) { s.OttNotifGioco, s.Paused, s.Mode = true, false, "normale" })
	foto := `{"reg":[{"path":"HKCU:\\` + strings.ReplaceAll(chiaveToastOtt, `\`, `\\`) + `","name":"ToastEnabled","exists":true,"value":0,"kind":"DWord"}]}`
	_ = setDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled", 1)
	ottNotificheInizio()
	if !notificheInPausaOtt() {
		t.Fatal("la pausa non è partita")
	}
	if f := fotoConPrimaVera(foto); !strings.Contains(f, `"value":1`) {
		t.Error("foto con i fumetti spenti:", f)
	}
	chiusuraPartita.Store(true)
	ottNotificheFine()
	ottNotificheInizio()
	if v, _ := regDword(registry.CURRENT_USER, chiaveToastOtt, "ToastEnabled"); v != 1 || notificheInPausaOtt() {
		t.Error("spenti durante la chiusura")
	}
	if f := fotoConPrimaVera(foto); strings.Contains(f, `"value":1`) {
		t.Error("senza pausa la foto non cambia:", f)
	}
	time.Sleep(300 * time.Millisecond)
}

// 316: la lista delle sessioni si legge e non va in errore.
func TestGiro11Sessioni(t *testing.T) {
	t.Log("davanti:", sessioneDavanti(), "altra attiva:", altraSessioneAttiva())
}
