package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Correzioni-2 (UFF-01 + BUG-C2-02): con settings.json che non si salva (al posto del file temporaneo
// una cartella piena, come un disco a 0 byte) nessuna scelta della pagina risponde "ok" e in memoria
// resta il valore di prima. Gira su Windows (pacchetto principale); su Linux la stessa prova con le
// funzioni vere: collaudo/correzioni-2/strumenti/setter/prova.sh.
func TestCorrezioni2SceltaNonSalvata(t *testing.T) {
	vecchioDir, vecchie, vOk, vDetto := appDir, settings, settingsUltimoOk, settingsErrDetto
	appDir = t.TempDir()
	t.Cleanup(func() {
		setMu.Lock()
		appDir, settings, settingsUltimoOk, settingsErrDetto = vecchioDir, vecchie, vOk, vDetto
		setMu.Unlock()
	})
	setMu.Lock()
	settings = Settings{Mode: "normale", Lang: "it", Profile: "gioco", Onboarded: true, DiscordEvery: 6}
	settingsUltimoOk, settingsErrDetto = true, false
	setMu.Unlock()
	if !updateSettings(func(s *Settings) {}) {
		t.Fatal("cartella scrivibile: deve salvare")
	}
	if err := os.MkdirAll(filepath.Join(settingsPath()+".tmp", "dentro"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsPath()+".tmp", "dentro", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := setLook("ufficio"); r == "ok" {
		t.Errorf("setLook risponde %q anche se la modalità non si è salvata", r)
	}
	if officeMode() {
		t.Error("modalità non salvata ma cambiata in memoria")
	}
	for nome, r := range map[string]string{
		"setBenchAround": setBenchAround(true), "setCloseToTray": setCloseToTray(false), "setDiscordEvery": setDiscordEvery(12),
		"sfondoMai": sfondoMai(true), "setOverlayPagina": setOverlayPagina(true, "sx"), "setOverlayItems": setOverlayItems([]string{ovAllItems[0]}),
		"unhideAllGames": unhideAllGames(),
	} {
		if r == "ok" {
			t.Errorf("%s risponde \"ok\" anche se settings.json non si è salvato", nome)
		}
	}
	setMu.Lock()
	s := settings
	setMu.Unlock()
	if s.BenchAround || s.NoCloseToTray || s.DiscordEvery != 6 || s.SfondoNoChiedere || s.OverlayOn {
		t.Errorf("scelte non salvate ma cambiate in memoria: %+v", s)
	}
	if err := (prefVere{}).ImpostaNotificheGioco(true); err == nil {
		t.Error("ImpostaNotificheGioco: nessun errore anche se non si è salvata")
	}
}
