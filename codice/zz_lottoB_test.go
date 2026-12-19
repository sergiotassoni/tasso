package main

// Test del lotto B (3.3.3): com'era, Boost, Test Boost, Ottimizza.

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

// P12: Boost acceso e PC riacceso (o nuovo accesso a Windows) dopo l'ultima scrittura di boost.json.
func TestLottoB_P12_BoostDaPrimaDellAccesso(t *testing.T) {
	scritto := time.Date(2026, 12, 16, 22, 0, 0, 0, time.UTC)
	prima, dopo := scritto.Add(-time.Hour), scritto.Add(time.Hour)
	casi := []struct {
		nome            string
		scritto, pc, ac time.Time
		atteso          bool
	}{
		{"mai scritto", time.Time{}, dopo, dopo, false},
		{"stessa sessione", scritto, prima, prima, false},
		{"PC riacceso", scritto, dopo, dopo, true},
		{"avvio rapido: PC non riacceso ma nuovo accesso", scritto, prima, dopo, true},
		{"ora di accesso sconosciuta", scritto, prima, time.Time{}, false},
	}
	for _, c := range casi {
		if got := boostDaPrimaDellAccesso(c.scritto, c.pc, c.ac); got != c.atteso {
			t.Errorf("%s: %v, atteso %v", c.nome, got, c.atteso)
		}
	}
}

func TestLottoB_P12_OraAccessoDaWTSINFO(t *testing.T) {
	adesso := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	accesso := adesso.Add(-2 * time.Hour)
	b := make([]byte, 216)
	metti := func(o int, tm time.Time) {
		binary.LittleEndian.PutUint64(b[o:], uint64(tm.UnixNano()/100)+116444736000000000)
	}
	metti(200, accesso)
	metti(208, adesso)
	if got := oraAccessoDaWTSINFO(b, adesso); !got.Equal(accesso) {
		t.Fatalf("accesso %v, atteso %v", got, accesso)
	}
	// struttura letta male (CurrentTime lontano da adesso): niente
	if got := oraAccessoDaWTSINFO(b, adesso.Add(72*time.Hour)); !got.IsZero() {
		t.Fatalf("con l'ora sbagliata doveva essere zero: %v", got)
	}
	if got := oraAccessoDaWTSINFO(b[:100], adesso); !got.IsZero() {
		t.Fatal("troppo corto: doveva essere zero")
	}
}

// C1A-3: il confronto con/senza Boost della cronologia solo nella stessa seduta (30 minuti, stessi Hz).
func TestLottoB_C1A3_StessaSeduta(t *testing.T) {
	ora := time.Date(2026, 12, 17, 21, 0, 0, 0, time.UTC)
	m := func(d time.Duration, hz int) *fpsResult {
		return &fpsResult{When: ora.Add(d).Format(time.RFC3339), Hz: hz}
	}
	if !stessaSeduta(m(0, 144), m(29*time.Minute, 144)) || !stessaSeduta(m(29*time.Minute, 144), m(0, 144)) {
		t.Error("29 minuti: stessa seduta")
	}
	if stessaSeduta(m(0, 144), m(31*time.Minute, 144)) || stessaSeduta(m(0, 144), m(0, 60)) {
		t.Error("31 minuti o Hz diversi: non è la stessa seduta")
	}
	if stessaSeduta(&fpsResult{When: "x"}, m(0, 0)) || stessaSeduta(nil, m(0, 0)) {
		t.Error("data rovinata: niente confronto")
	}
}

// G1-N2: una finestra normale ingrandita senza barra delle applicazioni copre lo schermo, ma non è un gioco.
func TestLottoB_G1N2_IngranditaNonGioco(t *testing.T) {
	schermo := [4]int32{0, 0, 1920, 1080}
	if !copreSchermo([4]int32{-8, -8, 1928, 1088}, schermo) {
		t.Fatal("il rettangolo di una finestra ingrandita copre lo schermo: il filtro serve prima")
	}
	if !ingranditaConCornice(true, 0x14CF0000) { // WS_OVERLAPPEDWINDOW | WS_VISIBLE | WS_MAXIMIZE
		t.Error("finestra ingrandita con cornice non riconosciuta")
	}
	if ingranditaConCornice(true, 0x94000000) || ingranditaConCornice(false, 0x14CF0000) { // WS_POPUP senza cornice; non ingrandita
		t.Error("gioco senza bordi preso per finestra normale")
	}
}

// G6-1: il tipo di sfondo di Windows e quando "Rimetti il mio" rimette solo l'immagine.
func TestLottoB_G61_TipoSfondo(t *testing.T) {
	for v, atteso := range map[uint64]string{0: "immagine", 1: "colore", 2: "presentazione", 3: "spotlight", 9: ""} {
		if got := tipoSfondoDa(v); got != atteso {
			t.Errorf("BackgroundType %d: %q, atteso %q", v, got, atteso)
		}
	}
	if !sfondoSoloImmagine("presentazione") || !sfondoSoloImmagine("spotlight") || sfondoSoloImmagine("immagine") || sfondoSoloImmagine("") {
		t.Error("sfondoSoloImmagine")
	}
}

// G1-N11: un errore di lettura che si ripete non fa girare parsePresentMon per sempre.
type lettoreRotto struct{ n int }

func (l *lettoreRotto) Read(p []byte) (int, error) {
	if l.n == 0 {
		l.n++
		return copy(p, "Application,ProcessID,MsBetweenPresents\n"), nil
	}
	return 0, errors.New("disco rotto")
}

func TestLottoB_G1N11_ErroreDiLettura(t *testing.T) {
	fatto := make(chan struct{})
	go func() { _, _ = parsePresentMon(&lettoreRotto{}, ""); close(fatto) }()
	select {
	case <-fatto:
	case <-time.After(5 * time.Second):
		t.Fatal("parsePresentMon gira per sempre con un errore di lettura")
	}
}

// C1A-16: LoL e Dota 2 sono giochi a puntatore: il Boost non tocca l'accelerazione del mouse.
func TestLottoB_C1A16_MouseGiochiAPuntatore(t *testing.T) {
	for _, g := range []string{"League of Legends", "League of Legends.exe", "dota2"} {
		if competitiveGame(g) {
			t.Errorf("%s: preso per sparatutto", g)
		}
	}
	if !competitiveGame("VALORANT-Win64-Shipping") || !competitiveGame("cs2") {
		t.Error("gli sparatutto devono restare")
	}
}

// C3B-N5: impronta dei file .cmd per tornare come prima.
func TestLottoB_C3BN5_Impronta(t *testing.T) {
	dati := []byte("@echo off\r\nsc config x start= auto\r\n")
	h := "ff" // sbagliata
	if confrontaImpronta(dati, "") != improntaManca || confrontaImpronta(dati, h) != improntaDiversa {
		t.Fatal("impronta mancante o diversa")
	}
	s := sha256.Sum256(dati)
	if confrontaImpronta(dati, strings.ToUpper(hex.EncodeToString(s[:]))+"\n") != improntaUguale {
		t.Fatal("impronta giusta (maiuscole e a capo come da PowerShell) non riconosciuta")
	}
	if confrontaImpronta(append(dati, 'x'), hex.EncodeToString(s[:])) != improntaDiversa {
		t.Fatal("file cambiato non visto")
	}
}
