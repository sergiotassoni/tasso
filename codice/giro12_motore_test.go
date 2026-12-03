package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sorpresa-40: con il disco pieno (o la cartella dati che non si scrive) settings.json non si salva.
// updateSettings lo deve dire (false), il file vero resta com'era byte per byte, e i setter che
// rispondono alla finestra non dicono "ok".
func TestImpostazioniNonSalvateDiscoPieno(t *testing.T) {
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
	if !updateSettings(func(s *Settings) { s.ShowAll = true }) {
		t.Fatal("cartella scrivibile: updateSettings deve dire che ha salvato")
	}
	prima, err := os.ReadFile(settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	// La cartella non si può più scrivere: al posto del file temporaneo c'è una cartella piena, che
	// non si toglie e su cui non si crea il file (come un disco a 0 byte: la scrittura non riesce).
	if err := os.MkdirAll(filepath.Join(settingsPath()+".tmp", "dentro"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(settingsPath()+".tmp", "dentro", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if updateSettings(func(s *Settings) { s.ShowAll = false }) {
		t.Fatal("cartella non scrivibile: updateSettings deve restituire false")
	}
	if r := setWeeklyPlan(3, 18, 4, 2); r == "ok" {
		t.Fatal("setWeeklyPlan risponde ok anche se il piano non si è salvato")
	}
	if r := setLang("en"); r == "ok" || r == "ok-manual" || r == "ok-riapre" {
		t.Fatalf("setLang risponde %q anche se la lingua non si è salvata", r)
	}
	setMu.Lock()
	lingua := settings.Lang
	setMu.Unlock()
	if lingua != "it" {
		t.Fatalf("lingua non salvata ma cambiata in memoria: %q", lingua)
	}
	if r := salvatoOk(updateSettings(func(s *Settings) { s.CoverInternet = true })); r != trGo(msgSalvaImpossibile) {
		t.Fatalf("setter generico: risposta %q", r)
	}
	dopo, err := os.ReadFile(settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(prima, dopo) {
		t.Fatal("settings.json cambiato anche se il salvataggio non è riuscito")
	}
	if !settingsErrDetto {
		t.Fatal("al primo errore va scritta una riga nel registro")
	}
	// Liberato lo spazio: il salvataggio torna a riuscire e lo dice.
	if err := os.RemoveAll(settingsPath() + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if !updateSettings(func(s *Settings) { s.ShowAll = false }) {
		t.Fatal("spazio di nuovo libero: updateSettings deve tornare true")
	}
}

// Giro 12 (controllori a sorpresa 23-40): i punti corretti negli script e nelle liste.
func TestGiro12Motore(t *testing.T) {
	// sorpresa-31: con AppLocker (modalità linguaggio limitato) ogni script si ferma alla prima riga
	// e lo dice; Tasso lo tratta come "script bloccati dall'ufficio", mai verde.
	corpo := strings.TrimPrefix(corpoScript("Say 'prova'"), "\uFEFF")
	if !strings.HasPrefix(corpo, psLimitato+"\r\n") {
		t.Errorf("la prima riga dello script non è il controllo della modalità limitata: %.120q", corpo)
	}
	if !strings.Contains(psLimitato, "LanguageMode -ne 'FullLanguage'") || !strings.Contains(psLimitato, "Write-Output 'LIMITATO'; exit 3") {
		t.Errorf("psLimitato: %q", psLimitato)
	}
	for nome, sc := range map[string]string{"agenda": psAgenda, "backup": backupScript} {
		if !strings.Contains(sc, "LanguageMode -ne 'FullLanguage'") || !strings.Contains(sc, "'LIMITATO'; exit 3") {
			t.Errorf("%s: manca il controllo della modalità limitata", nome)
		}
	}

	script := map[string]string{}
	for _, s := range allSteps {
		script[s.ID] = s.Script
	}
	// sorpresa-36: Hyper-V con il commutatore esterno sulla presa del cavo
	if s := script["of_ethernet"]; !strings.Contains(s, "-ComponentID 'vms_pp'") || strings.Index(s, "vms_pp") > strings.Index(s, "Restart-NetAdapter") {
		t.Error("of_ethernet: il controllo di Hyper-V (vms_pp) deve venire prima del riavvio della scheda")
	}
	if !strings.Contains(netUsageScript, "IPv4DefaultGateway") {
		t.Error("consumo rete: le schede virtuali senza gateway non vanno mostrate come Cavo")
	}
	// sorpresa-34: file doppi, prima i primi 64 KB e il tempo che si ferma in tempo
	for _, deve := range []string{"$fs.Read($buf, 0, 65536)", "foreach ($f in $cand)", "if ((Time-Left) -lt 180) { $tagliato = $true; break }", "Say 'Tempo finito: non ho confrontato tutti i file doppi.", "tagliato = $tagliato"} {
		if !strings.Contains(filesScanScript, deve) {
			t.Errorf("file doppi: manca %q", deve)
		}
	}
	// sorpresa-35: OBS non è un gioco
	if !steamNotGames["1905180"] || !notGameExe["obs64.exe"] || !notGameExe["obs32.exe"] {
		t.Error("OBS Studio (anche da Steam) non deve essere preso per un gioco")
	}
}

// sorpresa-28: i file confermati si distruggono anche se intanto si sceglie di nuovo; e chi non è
// nell'elenco preso all'inizio viene rifiutato.
func TestShredElencoPresoAllInizio(t *testing.T) {
	pickMu.Lock()
	vecchio := lastPicked
	lastPicked = map[string]bool{`C:\a1.mp4`: true}
	pickMu.Unlock()
	t.Cleanup(func() { pickMu.Lock(); lastPicked = vecchio; pickMu.Unlock() })
	scelti := map[string]bool{`C:\a1.mp4`: true, `C:\a2.mp4`: true}
	if m := shredMotivo(`C:\a2.mp4`, scelti); m == "non l'hai scelto tu dalla finestra" {
		t.Error("file confermato rifiutato perché nel frattempo l'elenco della finestra è cambiato")
	}
	if m := shredMotivo(`C:\b.mp4`, scelti); m != "non l'hai scelto tu dalla finestra" {
		t.Errorf("file non scelto: motivo %q", m)
	}
}

// sorpresa-28: "Chiudi Tasso" non chiude a metà di Distruggi file, e lo dice.
func TestNonSiChiudeDuranteDistruggi(t *testing.T) {
	busyMu.Lock()
	prima := busy["shred"]
	busy["shred"] = true
	busyMu.Unlock()
	t.Cleanup(func() { busyMu.Lock(); busy["shred"] = prima; busyMu.Unlock() })
	if !tassoNonSiChiude() {
		t.Error("Tasso si chiude durante Distruggi file")
	}
	if f := fraseNonSiChiude(); !strings.Contains(f, "distruggendo") {
		t.Errorf("frase sbagliata: %q", f)
	}
}
