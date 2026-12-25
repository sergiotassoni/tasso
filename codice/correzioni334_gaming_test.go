package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tasso/ottimizza"
)

// Correzioni 3.3.4 della parte Gaming (controllo del 24/12): una prova per ogni errore corretto.

// Il giro del Boost acceso a mano non tratta il gioco come "nuovo" (programmi chiusi, accelerazione
// del mouse tolta) mentre il Test Boost misura; appena il test finisce sì.
func TestC334BoostGiroFermoDuranteTest(t *testing.T) {
	for _, c := range []struct {
		cur, man string
		test     bool
		vuole    bool
	}{
		{"cs2", "", false, true},
		{"cs2", "", true, false}, // Test Boost in corso: il mouse non si tocca
		{"cs2", "CS2", false, false},
		{"cs2", "valorant", false, true},
		{"cs2", "valorant", true, false},
		{"", "cs2", false, false},
	} {
		if boostGiocoNuovo(c.cur, c.man, c.test) != c.vuole {
			t.Errorf("boostGiocoNuovo(%q, %q, %v) != %v", c.cur, c.man, c.test, c.vuole)
		}
	}
	f := g5funzione(t, g5leggi(t, "boost.go"), "boostWatcherGiro")
	if !strings.Contains(f, "if boostGiocoNuovo(cur, manGame, boostTestInCorso.Load()) {\n\t\t\t\t\tmanGame, measured, since = cur, \"\", time.Now()") {
		t.Error("boostWatcherGiro: il gioco nuovo va deciso da boostGiocoNuovo (mai durante il Test Boost)")
	}
	// con il Boost a mano il mouse si toglie solo dentro quel ramo (il Boost automatico salta già il
	// gioco del test con bSkip)
	if i, j := strings.Index(f, "boostGiocoNuovo("), strings.Index(f, "mouseAccelOff(cur)"); i < 0 || j < i || strings.Count(f, "mouseAccelOff(cur)") != 1 {
		t.Error("boostWatcherGiro: mouseAccelOff(cur) deve stare solo nel ramo del gioco nuovo")
	}
}

// ".EXE" maiuscolo: lo stesso gioco ha lo stesso nome dappertutto.
func TestC334SenzaExe(t *testing.T) {
	for in, out := range map[string]string{
		"gioco.exe": "gioco", "GIOCO.EXE": "GIOCO", "Gioco.Exe": "Gioco", "EXCEL.EXE": "EXCEL",
		"gioco": "gioco", ".exe": "", "exe": "exe", "": "", "gioco.exe.bak": "gioco.exe.bak", "città.EXE": "città",
	} {
		if g := senzaExe(in); g != out {
			t.Errorf("senzaExe(%q) = %q, volevo %q", in, g, out)
		}
	}
	// nessun TrimSuffix(".exe") che distingue le maiuscole nei punti corretti
	for file, funz := range map[string][]string{
		"boost.go":     {"fpsMeasureCtx", "parsePresentMon"},
		"games.go":     {"listHeavy", "boostEnd"},
		"extras.go":    {"trovaGioco"},
		"boost_piu.go": {"boostPiuSottofondo"},
	} {
		src := g5leggi(t, file)
		for _, n := range funz {
			if !strings.Contains(src, "\nfunc "+n+"(") {
				continue // funzione rinominata: vale il controllo su tutto il file qui sotto
			}
			if f := g5funzione(t, src, n); !strings.Contains(f, "senzaExe(") {
				t.Errorf("%s: %s deve usare senzaExe", file, n)
			}
		}
		for _, r := range strings.Split(src, "\n") {
			if strings.Contains(r, `, ".exe")`) && strings.Contains(r, "strings.TrimSuffix(") && !strings.Contains(r, "strings.ToLower(") {
				t.Errorf("%s: TrimSuffix(\".exe\") che distingue le maiuscole: %s", file, strings.TrimSpace(r))
			}
		}
	}
}

// "Ottimizza prima di giocare" (scheda vecchia): la modalità "originale" resta "originale".
func TestC334BoostStartOriginale(t *testing.T) {
	f := g5funzione(t, g5leggi(t, "games.go"), "boostStart")
	if !strings.Contains(f, `if _, ok := modeScripts[prev]; !ok && prev != "originale" {`) {
		t.Error(`boostStart: "originale" non deve diventare "normale" (come boostOnOpt)`)
	}
	if _, ok := modeScripts["originale"]; ok {
		t.Error(`modeScripts ha uno script per "originale": la prova va rivista`)
	}
	if !strings.Contains(g5funzione(t, g5leggi(t, "games.go"), "boostEnd"), "setModeBoost(back)") {
		t.Error("boostEnd deve rimettere la modalità con setModeBoost (che sa rimettere \"originale\")")
	}
}

// Regola con Tasso: registro E file della grafica non rimessi insieme: il file resta ricordato.
func TestC334UndoRicordaIniNonRimesso(t *testing.T) {
	app, _ := preparaApp(t)
	vecchie, vecchieRO := settings, settingsReadOnly
	t.Cleanup(func() { settings, settingsReadOnly = vecchie, vecchieRO })
	settings, settingsReadOnly = Settings{}, false
	// un file che restoreIniBackup rifiuta (non è GameUserSettings.ini), con la sua copia accanto
	ini := filepath.Join(app, "Altro.ini")
	if err := os.WriteFile(ini+".tasso-backup", []byte("prima"), 0o644); err != nil {
		t.Fatal(err)
	}
	// un valore del registro che non si può rimettere: la chiave non esiste
	chiave := "prio|tasso-prova-334-non-esiste.exe"
	id := "prova334"
	settings.GameTunes = map[string]*GameTune{id: {Name: "Prova", Prev: map[string]string{chiave: "13"}, Ini: ini}}
	if r := gameTuneUndoQuiet(id, false); r != "!reg" {
		t.Fatalf("gameTuneUndoQuiet = %q, volevo !reg", r)
	}
	gt := settings.GameTunes[id]
	if gt == nil {
		t.Fatal("la regolazione è sparita con valori ancora da rimettere")
	}
	if gt.Prev[chiave] != "13" {
		t.Errorf("valore del registro non rimesso dimenticato: %v", gt.Prev)
	}
	if gt.Ini != ini {
		t.Errorf("file della grafica non rimesso dimenticato: Ini = %q", gt.Ini)
	}
	// solo il registro non rimesso (il file non c'era): Ini resta vuoto come prima
	settings.GameTunes = map[string]*GameTune{id: {Name: "Prova", Prev: map[string]string{chiave: "13"}}}
	if r := gameTuneUndoQuiet(id, false); r != "!reg" || settings.GameTunes[id] == nil || settings.GameTunes[id].Ini != "" {
		t.Errorf("solo registro: %q %+v", r, settings.GameTunes[id])
	}
}

// Regola con Tasso: il salvataggio finale non riuscito si dice (mai "Fatto!" e basta).
func TestC334TuneSalvataggioFinaleControllato(t *testing.T) {
	f := g5funzione(t, g5leggi(t, "gametune.go"), "gameTuneApply")
	i := strings.Index(f, "salvata := updateSettings(func(s *Settings) {")
	j := strings.Index(f, "if !salvata {\n")
	k := strings.Index(f, `"partial": len(failed) > 0`)
	if i < 0 || j < i || k < j {
		t.Fatal("gameTuneApply: il salvataggio finale va controllato prima di rispondere alla finestra")
	}
	blocco := f[j:k]
	if !strings.Contains(blocco, "failed = append(failed, msgTuneNonSalvata)") || !strings.Contains(blocco, "msgs = append([]string{msgTuneNonSalvata}, msgs...)") {
		t.Error("gameTuneApply: il salvataggio non riuscito va detto per primo e contato tra le cose non fatte")
	}
}

// Driver NVIDIA: i pacchetti scaricati vecchi si tolgono, solo i nomi di Tasso, quelli freschi restano.
func TestC334PacchettiNvidiaVecchi(t *testing.T) {
	dir := t.TempDir()
	ora := time.Now()
	metti := func(nome string, eta time.Duration) string {
		p := filepath.Join(dir, nome)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, ora.Add(-eta), ora.Add(-eta)); err != nil {
			t.Fatal(err)
		}
		return p
	}
	vecchio := metti("nvidia-561.09.exe", 3*time.Hour)
	meta := metti("nvidia-566.14.exe.part", 2*time.Hour)
	fresco := metti("nvidia-566.36.exe", 5*time.Minute)
	stato := metti("stato.json", 30*24*time.Hour)
	altro := metti("setup-nvidia.exe", 30*24*time.Hour)
	if err := os.Mkdir(filepath.Join(dir, "nvidia-cartella.exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if n := gdTogliPacchetti(dir, gdPacchettoTiene, ora); n != 2 {
		t.Errorf("tolti %d, volevo 2", n)
	}
	for _, p := range []string{vecchio, meta} {
		if fileExists(p) {
			t.Errorf("%s doveva andare via", filepath.Base(p))
		}
	}
	for _, p := range []string{fresco, stato, altro, filepath.Join(dir, "nvidia-cartella.exe")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s doveva restare", filepath.Base(p))
		}
	}
	if gdPacchettoTiene < 10*time.Minute || gdPacchettoTiene > 2*time.Hour {
		t.Errorf("gdPacchettoTiene = %v: deve bastare per rispondere alla domanda, ma non restare per giorni", gdPacchettoTiene)
	}
}

// Driver NVIDIA: il pacchetto messo da parte scade solo se nel frattempo non è partita un'altra installazione.
func TestC334PacchettoScaduto(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "nvidia-566.36.exe")
	scrivi := func() {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gdMu.Lock()
	giroPrima, cancelPrima := gdGiro, gdCancel
	gdGiro, gdCancel = 7, nil
	gdMu.Unlock()
	t.Cleanup(func() {
		gdMu.Lock()
		gdGiro, gdCancel = giroPrima, cancelPrima
		gdMu.Unlock()
	})
	scrivi()
	if gdPacchettoScaduto(p, 6) || !fileExists(p) {
		t.Error("tolto il pacchetto anche se è partita un'altra installazione (giro diverso)")
	}
	gdMu.Lock()
	gdCancel = func() {}
	gdMu.Unlock()
	if gdPacchettoScaduto(p, 7) || !fileExists(p) {
		t.Error("tolto il pacchetto con un'installazione in corso")
	}
	gdMu.Lock()
	gdCancel = nil
	gdMu.Unlock()
	if !gdPacchettoScaduto(p, 7) || fileExists(p) {
		t.Error("il pacchetto scaduto doveva andare via")
	}
	// gpuDrvInstall: ogni uscita dopo il download lo toglie, tranne dove serve ancora (tieni)
	f := g5funzione(t, g5leggi(t, "gpudriver.go"), "gpuDrvInstall")
	scarica, firma := strings.Index(f, "gdDownload(ctx, u, ver)"), strings.Index(f, "gdLockVerify(p)")
	togli := strings.Index(f, "if !tieni {\n\t\t\t_ = os.Remove(p)")
	if scarica < 0 || togli < scarica || firma < togli {
		t.Fatal("gpuDrvInstall: il defer che toglie il pacchetto va messo subito dopo il download, prima della firma (così gira dopo la chiusura della maniglia)")
	}
	if strings.Count(f, "tieni = true") != 2 || !strings.Contains(f, "gdPacchettoScaduto(p, giro)") {
		t.Error("gpuDrvInstall: il pacchetto resta solo per la domanda sul punto di ripristino e per caricatore/gioco, e poi scade")
	}
	if !strings.Contains(g5leggi(t, "main.go"), "go gdPacchettoVecchio()") {
		t.Error("all'avvio va tolto il pacchetto NVIDIA rimasto da una volta scorsa")
	}
}

// Driver NVIDIA: dopo "Torna al driver di prima" finito col riavvio, lo stato non resta a metà.
func TestC334StatoDopoRitorno(t *testing.T) {
	vuoto := gpuDrvState{}
	// ritorno 566.36 -> 561.09 arrivato dopo il riavvio: stato svuotato (niente più "torna al driver di prima")
	rit := gpuDrvState{PrevVer: "566.36", NewVer: "561.09", When: "24/12/2026 10:00"}
	if gdStatoDopoRitorno(rit, "561.09") != vuoto {
		t.Error("ritorno arrivato: lo stato doveva svuotarsi")
	}
	// riavvio ancora in attesa, o driver non ancora cambiato: resta
	att := rit
	att.Reboot = true
	if gdStatoDopoRitorno(att, "561.09") != att || gdStatoDopoRitorno(rit, "566.36") != rit {
		t.Error("ritorno non ancora arrivato: lo stato doveva restare")
	}
	// aggiornamento normale (in avanti): resta, con o senza indirizzo del driver di prima
	for _, s := range []gpuDrvState{
		{PrevVer: "561.09", PrevURL: "https://us.download.nvidia.com/Windows/561.09/561.09-desktop-win10-win11-64bit-international-dch-whql.exe", NewVer: "566.36"},
		{PrevVer: "561.09", NewVer: "566.36"},
		{PrevVer: "599.99", NewVer: "600.12"},
	} {
		if gdStatoDopoRitorno(s, s.NewVer) != s {
			t.Errorf("aggiornamento normale %s -> %s: lo stato doveva restare", s.PrevVer, s.NewVer)
		}
	}
	f := g5funzione(t, g5leggi(t, "gpudriver.go"), "gpuDrvCheck")
	if i, j := strings.Index(f, "gdStatoDopoRitorno(st, g.Ver)"), strings.Index(f, `"canUndo":`); i < 0 || j < i {
		t.Error("gpuDrvCheck: lo stato del ritorno va sistemato prima di dire canUndo alla pagina")
	}
}

// Voto del disco: la velocità di lettura si calcola sui byte letti davvero.
func TestC334VelocitaLetta(t *testing.T) {
	if v, ok := velocitaLetta(256<<20, 2); !ok || v != float64(128<<20) {
		t.Errorf("lettura intera: %v %v", v, ok)
	}
	if v, ok := velocitaLetta(64<<20, 2); !ok || v != float64(32<<20) {
		t.Errorf("lettura fermata prima: %v %v (non va divisa tutta la dimensione)", v, ok)
	}
	if _, ok := velocitaLetta(0, 1); ok {
		t.Error("niente letto: nessuna velocità")
	}
	if _, ok := velocitaLetta(4096, 0); ok {
		t.Error("tempo zero: nessuna velocità")
	}
	f := g5funzione(t, g5leggi(t, "bench.go"), "diskScoreMB")
	if !strings.Contains(f, "letti += int(n)") || !strings.Contains(f, "velocitaLetta(letti, time.Since(start).Seconds())") || strings.Contains(f, "r := float64(size)") {
		t.Error("diskScoreMB: la lettura va contata sui byte letti")
	}
}

// Scheda video preferita: Ottimizza tutto non la mette da solo (come dice fpscheck.go).
func TestC334SchedaVideoAScelta(t *testing.T) {
	m, ok := ottimizza.Trova("gpupref")
	if !ok || !m.AScelta || m.MotivoScelta != ottimizza.MsgASceltaGPU {
		t.Fatalf("gpupref deve essere a scelta, con la sua frase: %+v", m)
	}
	if h, ok := ottimizza.Trova("hags"); !ok || !h.AScelta || h.MotivoScelta != "" {
		t.Error("hags resta a scelta con la frase di sempre")
	}
	for _, vietata := range []string{"FPS in più", "più FPS"} {
		if strings.Contains(ottimizza.MsgASceltaGPU, vietata) {
			t.Errorf("la frase promette FPS: %q", ottimizza.MsgASceltaGPU)
		}
	}
	if !strings.Contains(g5leggi(t, "fpscheck.go"), `scheda video potente per il gioco (portatili): MAI da sola, solo con "Sistemalo"`) {
		t.Error("fpscheck.go: è cambiata la regola della scheda video potente? Allora va rivista anche gpupref")
	}
	// l'interruttore della voce (applicaUnaOtt) la può accendere
	if !strings.Contains(g5funzione(t, g5leggi(t, "ottimizza_win.go"), "applicaUnaOtt"), "a.AScelta = true") {
		t.Error("applicaUnaOtt deve poter accendere le voci a scelta")
	}
}

// Frasi esatte: il piano energetico solo se era sceso; "rallenta per il caldo" solo col segnale vero.
func TestC334FrasiEsatte(t *testing.T) {
	if p := profiloFraseModo(true); !strings.Contains(p, "piano energetico non era più al massimo") {
		t.Errorf("piano sceso: %q", p)
	}
	if p := profiloFraseModo(false); strings.Contains(p, "piano energetico") || !strings.Contains(p, "modalità") {
		t.Errorf("solo modalità cambiata: %q", p)
	}
	f := g5funzione(t, g5leggi(t, "gameprofile.go"), "profileCheck")
	if !strings.Contains(f, "pianoGiu := !highPlanActive()") || !strings.Contains(f, "profiloFraseModo(pianoGiu)") || strings.Index(f, "pianoGiu := !highPlanActive()") > strings.Index(f, "setMode(p.Mode)") {
		t.Error("profileCheck: il piano va letto PRIMA di rimettere la modalità, e la frase scelta da lì")
	}
	ti, pe, gu := gpuCaldaFrasi(true)
	if !strings.Contains(ti, "rallenta per il caldo") || pe == "" || gu == "" {
		t.Errorf("con rallentamento: %q", ti)
	}
	ti, pe, gu = gpuCaldaFrasi(false)
	if strings.Contains(ti, "rallenta") || !strings.Contains(ti, "molto calda") || !strings.Contains(pe, "può") || strings.Contains(gu, "smette di rallentare") {
		t.Errorf("solo temperatura alta: %q / %q / %q", ti, pe, gu)
	}
	if !strings.Contains(g5funzione(t, g5leggi(t, "fpscheck.go"), "fpsFindings"), "gpuCaldaFrasi(last.Throttle)") {
		t.Error("fpsFindings: le frasi del caldo dipendono dal segnale di rallentamento")
	}
}

// Backup su chiavetta FAT32: stessa ora entro 2 secondi, non ricopia tutto.
func TestC334BackupOraFAT(t *testing.T) {
	s := g5leggi(t, "extras2.go")
	if !strings.Contains(s, "'/XA:SHO', '/FFT')") {
		t.Error("backup: robocopy con /FFT (ore a passi di 2 secondi delle chiavette FAT32)")
	}
	if !strings.Contains(s, "[Math]::Abs(($q.LastWriteTimeUtc - $it.LastWriteTimeUtc).TotalSeconds) -le 2") || strings.Contains(s, "$q.LastWriteTimeUtc -eq $it.LastWriteTimeUtc") {
		t.Error("backup: la copia file per file deve accettare 2 secondi di differenza")
	}
}
