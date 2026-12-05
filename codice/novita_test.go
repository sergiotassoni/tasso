package main

import (
	"testing"
	"time"
)

func TestSegnaNovita(t *testing.T) {
	oggi := time.Date(2026, 11, 28, 10, 0, 0, 0, time.Local)
	var s Settings
	if !segnaNovita(&s, "3.2", oggi) || s.NovitaDal != "2026-11-28" || s.NovitaVer != "3.2" {
		t.Fatalf("primo avvio: %q %q", s.NovitaDal, s.NovitaVer)
	}
	// riavvio, reinstallazione o aggiornamento alla stessa versione (anche 3.2.1): non cambia
	for _, v := range []string{"3.2", "3.2.1"} {
		if segnaNovita(&s, v, oggi.AddDate(0, 0, 20)) || s.NovitaDal != "2026-11-28" {
			t.Fatalf("%s: la data è cambiata in %q", v, s.NovitaDal)
		}
	}
	if got := novitaFino(&s); got != "2026-12-12" {
		t.Fatalf("fine: %q", got)
	}
	// versione nuova: data nuova
	if !segnaNovita(&s, "3.3", oggi.AddDate(0, 1, 0)) || s.NovitaDal != "2026-12-28" || s.NovitaVer != "3.3" {
		t.Fatalf("3.3: %q %q", s.NovitaDal, s.NovitaVer)
	}
	// data rovinata: si rimette
	s.NovitaDal = "boh"
	if !segnaNovita(&s, "3.3", oggi) || s.NovitaDal != "2026-11-28" {
		t.Fatalf("data rovinata: %q", s.NovitaDal)
	}
	if novitaFino(&Settings{}) != "" {
		t.Fatal("senza data deve essere vuoto")
	}
}

// fin331-18: la scheda "Novità della 3.3.1" ha la sua finestra di 14 giorni.
func TestSegnaNovitaPatch(t *testing.T) {
	// chi aveva la 3.3 dal 4/12 e aggiorna alla 3.3.1 il 20/12
	s := Settings{NovitaVer: "3.3", NovitaDal: "2026-12-04"}
	il20 := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	if segnaNovita(&s, "3.3.1", il20) {
		t.Fatal("la 3.3.1 non deve far ripartire il conto della 3.3")
	}
	if !segnaNovitaPatch(&s, "3.3.1", il20) || s.NovitaPatchVer != "3.3.1" {
		t.Fatalf("primo avvio della 3.3.1: %+v", s)
	}
	if got := novitaPatchFino(&s); got != "2027-01-03" {
		t.Fatalf("novitaPatchFino: %q", got)
	}
	if got := novitaFino(&s); got != "2026-12-18" {
		t.Fatalf("novitaFino non deve cambiare: %q", got)
	}
	// secondo avvio: niente cambia
	if segnaNovitaPatch(&s, "3.3.1", il20.AddDate(0, 0, 3)) || novitaPatchFino(&s) != "2027-01-03" {
		t.Fatalf("secondo avvio: %+v", s)
	}
	// 3.3.2: la finestra riparte per la scheda nuova
	if !segnaNovitaPatch(&s, "3.3.2", il20.AddDate(0, 1, 0)) || s.NovitaPatchVer != "3.3.2" || s.NovitaPatchDal != "2027-01-20" {
		t.Fatalf("3.3.2: %+v", s)
	}
	// una versione vecchia (piano B, ritorno alla 3.3.1) non la tocca
	if segnaNovitaPatch(&s, "3.3.1", il20.AddDate(0, 2, 0)) || s.NovitaPatchVer != "3.3.2" {
		t.Fatalf("versione più vecchia: %+v", s)
	}
	// data rovinata: si rimette
	s.NovitaPatchDal = "boh"
	if !segnaNovitaPatch(&s, "3.3.2", il20) || s.NovitaPatchDal != "2026-12-20" {
		t.Fatalf("data rovinata: %+v", s)
	}
	if novitaPatchFino(&Settings{}) != "" {
		t.Fatal("senza data deve essere vuoto")
	}
}

// fin331-15: prima apertura con l'orologio nel futuro: rimessa l'ora giusta, la data si rifà.
func TestNovitaOrologioNelFuturo(t *testing.T) {
	s := Settings{NovitaVer: "3.3", NovitaDal: "2036-05-01", NovitaPatchVer: "3.3.1", NovitaPatchDal: "2036-05-01"}
	oggi := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)
	if !segnaNovita(&s, "3.3.1", oggi) || s.NovitaDal != "2026-12-06" {
		t.Fatalf("NovitaDal nel futuro non rifatta: %q", s.NovitaDal)
	}
	if !segnaNovitaPatch(&s, "3.3.1", oggi) || s.NovitaPatchDal != "2026-12-06" {
		t.Fatalf("NovitaPatchDal nel futuro non rifatta: %q", s.NovitaPatchDal)
	}
	// domani (fuso orario) va ancora bene: non si tocca
	s.NovitaDal = "2026-12-07"
	if segnaNovita(&s, "3.3.1", oggi) {
		t.Fatal("un giorno di margine: non deve rifarla")
	}
}
