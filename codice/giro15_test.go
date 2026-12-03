package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Riunione dei 60, tavolo 4 (R1, R2): con il disco pieno la scelta non si salva, la pagina rimette
// l'interruttore com'era e anche in memoria deve tornare il valore di prima. Soprattutto i numeri
// anonimi: niente "acceso" in memoria, quindi niente invii in questa sessione.
func TestDiscoPienoRimetteIlValoreDiPrima(t *testing.T) {
	vecchioDir, vecchie, vOk, vDetto := appDir, settings, settingsUltimoOk, settingsErrDetto
	appDir = t.TempDir()
	t.Cleanup(func() {
		setMu.Lock()
		appDir, settings, settingsUltimoOk, settingsErrDetto = vecchioDir, vecchie, vOk, vDetto
		setMu.Unlock()
	})
	setMu.Lock()
	settings = Settings{Mode: "normale", Lang: "it", WeeklyDay: 1, WeeklyHour: 10, WeeklyLevel: 2, WeeklyEvery: 1}
	settingsUltimoOk, settingsErrDetto = true, false
	setMu.Unlock()
	if !updateSettings(func(s *Settings) { s.ShowAll = false }) {
		t.Fatal("cartella scrivibile: updateSettings deve dire che ha salvato")
	}
	// La cartella non si può più scrivere (come in TestImpostazioniNonSalvateDiscoPieno).
	if err := os.MkdirAll(filepath.Join(settingsPath()+".tmp", "dentro"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsPath()+".tmp", "dentro", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if r := setStats(true); r == "ok" {
		t.Fatal("setStats risponde ok anche se la scelta non si è salvata")
	}
	if statsOn() {
		t.Fatal("numeri anonimi accesi in memoria anche se la scelta non si è salvata")
	}
	setMu.Lock()
	st := settings.Stats
	setMu.Unlock()
	if st != nil {
		t.Fatalf("numeri anonimi: in memoria deve restare il valore di prima (nil), non %v", *st)
	}

	if r := setShowAll(true); r == "ok" {
		t.Fatal("setShowAll risponde ok")
	}
	if r := setCoverInternet(true); r == "ok" {
		t.Fatal("setCoverInternet risponde ok")
	}
	if r := setAutoUpdate(false); r == "ok" {
		t.Fatal("setAutoUpdate risponde ok")
	}
	if r := setWeeklyPlan(3, 18, 4, 2); r == "ok" {
		t.Fatal("setWeeklyPlan risponde ok")
	}
	setMu.Lock()
	s := settings
	setMu.Unlock()
	if s.ShowAll || s.CoverInternet || s.NoAutoUpdate {
		t.Fatalf("valori cambiati in memoria anche se non salvati: ShowAll=%v CoverInternet=%v NoAutoUpdate=%v", s.ShowAll, s.CoverInternet, s.NoAutoUpdate)
	}
	if s.WeeklyDay != 1 || s.WeeklyHour != 10 || s.WeeklyLevel != 2 || s.WeeklyEvery != 1 {
		t.Fatalf("piano della pulizia cambiato in memoria: %d %d %d %d", s.WeeklyDay, s.WeeklyHour, s.WeeklyLevel, s.WeeklyEvery)
	}
}
