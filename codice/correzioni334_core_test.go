package main

// Correzioni della 3.3.4 (controllo del 24/12): Discord che bloccava Tasso, conferma del Telecomando,
// file "com'era" di HWiNFO letto senza controlli, ventole già viste, forza della password, avanzamento
// degli aggiornamenti dei programmi, mirino, piccole cose della pagina.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func c334Leggi(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// "Invia una prova" con l'invio automatico spento: buildReport chiamava trGo con setMu già preso e
// Tasso restava fermo per sempre. Deve finire e lasciare libero il lucchetto.
func TestC334DiscordReportNonBlocca(t *testing.T) {
	preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale", Lang: "it"}, false, nil // DiscordOn spento
	fatto := make(chan map[string]interface{}, 1)
	go func() { fatto <- buildReport("prova") }()
	select {
	case r := <-fatto:
		b, _ := json.Marshal(r)
		if !strings.Contains(string(b), "Spento") {
			t.Error("con l'invio automatico spento il prossimo report deve dire Spento")
		}
		if strings.Contains(string(b), "Acceso da") || !strings.Contains(string(b), "Dall'ultimo riavvio") {
			t.Error("etichetta del tempo: deve dire \"Dall'ultimo riavvio\" (GetTickCount64 conta da lì)")
		}
	case <-time.After(150 * time.Second):
		t.Fatal("buildReport non finisce con l'invio automatico spento (setMu preso due volte?)")
	}
	if !setMu.TryLock() {
		t.Fatal("setMu è rimasto preso dopo buildReport")
	}
	setMu.Unlock()
}

// La conferma di "Stacca" e "Scollega tutti" sta nello script del Telecomando, che non vede le
// variabili dello script principale: scriverne una lì è un errore che ferma il clic.
func TestC334TelecomandoConfermaNonUsaVariabiliDellAltroScript(t *testing.T) {
	h := c334Leggi(t, filepath.Join("ui", "index.html"))
	i := strings.Index(h, "/* TELECOMANDO: la pagina")
	if i < 0 {
		t.Fatal("script del Telecomando non trovato")
	}
	tel := h[i:]
	if regexp.MustCompile(`\bMODAL_CHIUSA\s*=[^=]`).MatchString(tel) {
		t.Error("lo script del Telecomando scrive MODAL_CHIUSA, che vive solo nello script principale")
	}
	if !strings.Contains(h[:i], "window.__tassoModalChiusa = ") || !strings.Contains(tel, "window.__tassoModalChiusa()") {
		t.Error("manca il passaggio window.__tassoModalChiusa tra i due script")
	}
	// niente altre variabili dello script principale scritte da qui (le "let" in maiuscolo dichiarate solo là)
	dichiarate := map[string]bool{}
	for _, m := range regexp.MustCompile(`\b(?:let|var|const)\s+([A-Z][A-Z0-9_]{2,})\b`).FindAllStringSubmatch(tel, -1) {
		dichiarate[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`,\s*([A-Z][A-Z0-9_]{2,})\s*=[^=]`).FindAllStringSubmatch(tel, -1) {
		dichiarate[m[1]] = true // let A = 1, B = 2
	}
	for _, m := range regexp.MustCompile(`(?m)(?:^|[;{(\s])([A-Z][A-Z0-9_]{2,})\s*=[^=>]`).FindAllStringSubmatch(tel, -1) {
		if !dichiarate[m[1]] {
			t.Errorf("lo script del Telecomando scrive %s senza dichiararla", m[1])
		}
	}
}

// hwinfo-ini-com-era.json lo può scrivere qualunque programma dell'utente; Tasso lo usa da amministratore.
func TestC334IniComEraVoci(t *testing.T) {
	si := func(string) bool { return true }
	win, err := windows.GetSystemWindowsDirectory()
	if err != nil || win == "" {
		t.Skip("cartella di Windows non letta")
	}
	buona := map[string]string{"SensorsOnly": "10", "SensorsSM": "0", "MinimalizeSensors": "1"}
	if p, m := iniComEraVoceValida(`c:\users\io\desktop\hwinfo\hwinfo64.exe`, buona, si); m != "" || len(p) != 3 {
		t.Errorf("voce vera rifiutata: %q %v", m, p)
	}
	if _, m := iniComEraVoceValida(strings.ToLower(filepath.Join(programFilesDir(), "HWiNFO64", "HWiNFO64.exe")), buona, si); m != "" {
		t.Errorf("l'HWiNFO installato in Programmi è dell'utente e Tasso lo segna davvero: %q", m)
	}
	for _, exe := range []string{
		"", `hwinfo64.exe`, `..\hwinfo64.exe`, `\\server\c\hwinfo64.exe`, `\\?\c:\x\hwinfo64.exe`, `c:hwinfo64.exe`,
		`c:\x\win.exe`, `c:\x\hwinfo64.exe.txt`, `c:\x\..\y\hwinfo64.exe`, `c:\x\\hwinfo64.exe`, `c:\x\hwinfo64.exe:flusso`,
		`c:\x:y\hwinfo64.exe`, "c:\\x\n\\hwinfo64.exe", `c:/x/hwinfo64.exe`,
		win + `\hwinfo64.exe`, strings.ToUpper(win) + `\System32\HWiNFO64.exe`,
	} {
		if _, m := iniComEraVoceValida(exe, buona, si); m == "" {
			t.Errorf("percorso %q accettato", exe)
		}
	}
	if _, m := iniComEraVoceValida(`c:\x\hwinfo64.exe`, buona, func(string) bool { return false }); m == "" {
		t.Error("disco non del PC accettato")
	}
	// chiavi e valori: solo quelli che Tasso scrive; uno strano si salta, i buoni restano
	p, m := iniComEraVoceValida(`c:\x\hwinfo64.exe`, map[string]string{
		"SensorsOnly": "11", "Chiave\r\n[SezioneFinta]\r\nAltro": "1valore", "SensorsSM": "1x\r\n[Altra]\r\nk=v",
		"Theme": "11", "ShowWelcomeAndProgress": "2", "MinimalizeMainWnd": "1" + strings.Repeat("9", 80), "sensorsonly": "10",
	}, si)
	if m != "" || len(p) != 1 || p["SensorsOnly"] != "11" {
		t.Errorf("chiavi non filtrate: %q %v", m, p)
	}
	if _, m := iniComEraVoceValida(`c:\x\hwinfo64.exe`, map[string]string{"Altro": "11"}, si); m == "" {
		t.Error("voce senza chiavi valide accettata")
	}
}

func TestC334IniComEraRimettiSoloVociVere(t *testing.T) {
	app, _ := preparaApp(t)
	vecchio := hwIniDiscoLocale
	hwIniDiscoLocale = func(string) bool { return true }
	t.Cleanup(func() { hwIniDiscoLocale = vecchio })
	radice := filepath.Dir(app)
	finta := filepath.Join(radice, "protetta")
	vera := filepath.Join(radice, "hw")
	sparita := filepath.Join(radice, "sparita")
	for _, d := range []string{finta, vera, sparita} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(vera, "HWiNFO64.exe")
	_ = os.WriteFile(exe, []byte("MZ"), 0o644)
	ini := filepath.Join(vera, "HWiNFO64.INI")
	_ = os.WriteFile(ini, []byte("[Settings]\r\nSensorsOnly=1\r\nSensorsSM=1\r\nAltro=7\r\n"), 0o644)
	m := map[string]map[string]string{
		// quello che un programma senza permessi poteva far scrivere a Tasso da amministratore
		strings.ToLower(filepath.Join(finta, "win.exe")):      {"Chiave\r\n[SezioneFinta]\r\nAltro": "1valore"},
		strings.ToLower(filepath.Join(finta, "hwinfo64.exe")): {"SensorsOnly": "1x\r\n[SezioneFinta]\r\nAltro=1"},
		// l'HWiNFO non c'è più: niente file nuovo accanto
		strings.ToLower(filepath.Join(sparita, "hwinfo64.exe")): {"SensorsOnly": "10"},
		// la voce vera, con dentro anche una chiave messa da fuori
		strings.ToLower(exe): {"SensorsOnly": "10", "SensorsSM": "0", "Chiave\r\n[Finta]": "11"},
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(hwIniComEraFile(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	rimessi, rimasti := rimettiIniHWiNFOUtente()
	if rimessi != 1 || rimasti != 0 {
		t.Errorf("rimessi %d, rimasti %d (attesi 1 e 0)", rimessi, rimasti)
	}
	for _, f := range []string{filepath.Join(finta, "win.INI"), filepath.Join(finta, "hwinfo64.INI"), filepath.Join(sparita, "hwinfo64.INI")} {
		if _, err := os.Lstat(f); err == nil {
			t.Errorf("creato %s da una voce non valida", f)
		}
	}
	dopo := c334Leggi(t, ini)
	if strings.Contains(dopo, "Finta") || !strings.Contains(dopo, "SensorsOnly=0") || strings.Contains(dopo, "SensorsSM") || !strings.Contains(dopo, "Altro=7") {
		t.Errorf("HWiNFO64.INI vero non rimesso com'era: %q", dopo)
	}
	if _, err := os.Lstat(hwIniComEraFile()); err == nil {
		t.Error("il file com'era doveva sparire (niente più da rimettere)")
	}
}

// Le ventole già viste stanno in settings.json (prima nel localStorage, che nell'isola non resta).
func TestC334VentoleViste(t *testing.T) {
	preparaApp(t)
	vecchie, vecchieRO, vecchioG := settings, settingsReadOnly, settingsGrezzo
	t.Cleanup(func() { settings, settingsReadOnly, settingsGrezzo = vecchie, vecchieRO, vecchioG })
	settings, settingsReadOnly, settingsGrezzo = Settings{Mode: "normale"}, false, nil
	if setVentolaVista("CPU [RPM]") != "ok" || setVentolaVista("GPU Fan 1") != "ok" || setVentolaVista("CPU [RPM]") != "ok" {
		t.Fatal("ventole non salvate")
	}
	for _, n := range []string{"", "a\nb", strings.Repeat("x", 81), "a\x00b"} {
		if setVentolaVista(n) != "no" {
			t.Errorf("nome non valido accettato: %q", n)
		}
	}
	settings, settingsGrezzo = Settings{}, nil
	loadSettings()
	if v := ventoleViste(); len(v) != 2 || v[0] != "CPU [RPM]" || v[1] != "GPU Fan 1" {
		t.Fatalf("dopo il riavvio: %v", v)
	}
	for i := 0; i < 60; i++ {
		setVentolaVista("Ventola " + string(rune('A'+i%26)) + string(rune('a'+i/26)))
	}
	if n := len(ventoleViste()); n != ventoleVisteMax {
		t.Errorf("ventole ricordate: %d (massimo %d)", n, ventoleVisteMax)
	}
	h := c334Leggi(t, filepath.Join("ui", "dock.html"))
	if !strings.Contains(h, "window.goDockVentolaVista(n)") || !strings.Contains(h, "BOOT.ventoleViste") || strings.Contains(h, "USCITE = USCITE") {
		t.Error("dock.html: le ventole viste passano da Go (goDockVentolaVista, BOOT.ventoleViste)")
	}
	if !strings.Contains(c334Leggi(t, "dock_dati.go"), `w.Bind("goDockVentolaVista"`) || !strings.Contains(c334Leggi(t, "dock_finestra.go"), `"ventoleViste": ventoleViste()`) {
		t.Error("manca il collegamento Go delle ventole viste")
	}
	// solo ventole ferme mai viste girare: "nessuna in movimento", non "Windows non dà la velocità"
	if !strings.Contains(h, "(D.ventoleFerme || (D.ventole || []).length) ? _t('Nessuna ventola in movimento')") {
		t.Error("dock.html: con sole ventole ferme il messaggio deve essere \"Nessuna ventola in movimento\"")
	}
}

// La forza della password si calcola in due posti (pagina e vault.go): stessi tipi di carattere.
func TestC334ForzaPasswordLettereAccentate(t *testing.T) {
	// 14 caratteri, minuscole (anche accentate) e cifre: due tipi -> media, non forte
	if l := pwStrength("perchécosìpiù12"); l != 1 {
		t.Errorf("pwStrength con lettere accentate: %d (atteso 1)", l)
	}
	if l := pwStrength("Perchécosìpiù12"); l != 2 {
		t.Errorf("pwStrength con maiuscola: %d (atteso 2)", l)
	}
	h := c334Leggi(t, filepath.Join("ui", "index.html"))
	if !strings.Contains(h, `[/\p{Ll}/u, /\p{Lu}/u, /\p{Nd}/u, /[^\p{Ll}\p{Lu}\p{Nd}]/u]`) || strings.Contains(h, `[/[a-z]/, /[A-Z]/, /[0-9]/, /[^A-Za-z0-9]/]`) {
		t.Error("index.html: strength() deve contare i tipi di carattere come pwStrength (lettere Unicode)")
	}
}

// Avanzamento del programma in corso letto dall'uscita di winget: solo numeri che winget scrive.
func TestC334WingetAvanza(t *testing.T) {
	a := nuovoWingetAvanza()
	passo := func(l, fase string, pct int, fatto, totale string) {
		t.Helper()
		p := a.riga(l)
		if fase == "-" {
			if p != nil {
				t.Errorf("%q: non doveva cambiare niente, ha dato %v", l, p)
			}
			return
		}
		if p == nil || p["fase"] != fase || p["pct"] != pct || p["fatto"] != fatto || p["totale"] != totale {
			t.Errorf("%q: %v (attesi %s %d %q %q)", l, p, fase, pct, fatto, totale)
		}
	}
	passo("Found Finto Programma [Finto.Programma] Version 2.0", "-", 0, "", "")
	passo("This application is licensed to you by its owner.", "-", 0, "", "")
	passo("   - ", "-", 0, "", "")
	passo("Downloading https://example.invalid/finto-2.0.exe", "scarico", -1, "", "")
	passo("  ██▒▒▒▒  0.00 B / 85.4 MB", "scarico", 0, "0.00 B", "85.4 MB")
	passo("  ██▒▒▒▒  1024 KB / 85.4 MB", "scarico", 1, "1024 KB", "85.4 MB")
	passo("  ██▒▒▒▒  1024 KB / 85.4 MB", "-", 0, "", "")
	passo("  ████▒▒  42,7 MB / 85,4 MB", "scarico", 50, "42,7 MB", "85,4 MB")
	passo("  ████▒▒  99.9 MB / 85.4 MB", "-", 0, "", "") // più del totale: numeri che non tornano
	passo("  ██████  85.4 MB / 85.4 MB", "scarico", 100, "85.4 MB", "85.4 MB")
	passo("  ██████  100%", "-", 0, "", "") // durante lo scaricamento coi MB la percentuale è quella dei MB
	passo("Successfully verified installer hash", "installo", -1, "", "")
	passo("Starting package install...", "-", 0, "", "")
	passo("  ██▒▒▒▒  35%", "installo", 35, "", "")
	passo("  ██▒▒▒▒  135%", "-", 0, "", "")
	passo("Riuscito al 100%", "-", 0, "", "") // una frase con un numero non è una barra
	passo("Successfully installed", "-", 0, "", "")
	passo("Downloading https://example.invalid/dipendenza.msi", "scarico", -1, "", "")
	passo("  ██▒▒▒▒  1.00 GB / 2.00 GB", "scarico", 50, "1.00 GB", "2.00 GB")
	// pacchetti senza indirizzo (Store): solo la percentuale, la fase non si inventa
	b := nuovoWingetAvanza()
	if p := b.riga("  ██▒▒▒▒  12%"); p == nil || p["fase"] != "" || p["pct"] != 12 {
		t.Errorf("percentuale senza fase: %v", p)
	}
	if p := b.riga("Testo qualunque senza scaricamento"); p != nil {
		t.Errorf("una frase prima dello scaricamento non cambia fase: %v", p)
	}
	// lo script legge winget mentre lavora e la pagina lo mostra
	if !strings.Contains(updatesApplyScript, "function Run-WingetVivo(") || !strings.Contains(updatesApplyScript, "$code = Run-WingetVivo $wg ('upgrade '") ||
		!strings.Contains(updatesApplyScript, "Say ('WINGET ' + $l)") || strings.Contains(updatesApplyScript, "upgrade --all") {
		t.Error("updatesApplyScript: winget va letto mentre lavora (Run-WingetVivo), sempre un programma alla volta")
	}
	h := c334Leggi(t, filepath.Join("ui", "index.html"))
	for _, s := range []string{"onUpdatesPart(p){ updParte(p); }", "_t('Sto scaricando…')", "_t('Sto installando…')", "(UPD_PARTE || _t('in corso'))"} {
		if !strings.Contains(h, s) {
			t.Errorf("index.html: manca %s", s)
		}
	}
	if !strings.Contains(c334Leggi(t, "updates.go"), `emitRaw("onUpdatesPart", p)`) {
		t.Error("updates.go: l'avanzamento del programma in corso va mandato alla pagina")
	}
}

// Il mirino: se la finestra non nasce si riprova (come il pannellino), non "mai più fino al riavvio".
func TestC334MirinoRiprova(t *testing.T) {
	s := c334Leggi(t, "dock_mirino.go")
	if strings.Count(s, "mirNonPartito(\"") != 2 || !strings.Contains(s, "mirOnce = sync.Once{}") || !strings.Contains(s, "e != windows.Errno(1410)") {
		t.Error("dock_mirino.go: RegisterClassEx/CreateWindowEx falliti devono rimettere mirOnce (e la classe già registrata non è un errore)")
	}
	if strings.Count(s, "windows.NewCallback(mirWndProc)") != 1 || !strings.Contains(s, "mirCbOnce.Do(") {
		t.Error("dock_mirino.go: la funzione della finestra si registra una volta sola")
	}
	if !strings.Contains(c334Leggi(t, "dock_finestra.go"), "if im.Fa(\"mirino\") {\n\t\tstartMirino()") {
		t.Error("dock_finestra.go: cambiando le impostazioni dell'isola con il mirino acceso si riprova")
	}
	// il secondo startMirino non fa partire un altro filo; dopo mirNonPartito sì
	n := 0
	mirMu.Lock()
	mirOnce = sync.Once{}
	mirMu.Unlock()
	prova := func() { mirMu.Lock(); mirOnce.Do(func() { n++ }); mirMu.Unlock() }
	prova()
	prova()
	if n != 1 {
		t.Fatalf("partito %d volte", n)
	}
	mirNonPartito("prova")
	prova()
	if n != 2 {
		t.Errorf("dopo mirNonPartito non si riprova (%d)", n)
	}
	mirMu.Lock()
	mirOnce = sync.Once{}
	mirMu.Unlock()
}

// Piccole cose delle pagine: tasti che restavano bloccati e soglie diverse tra telefono e isola.
func TestC334PagineCosePiccole(t *testing.T) {
	h := c334Leggi(t, filepath.Join("ui", "index.html"))
	if strings.Contains(h, "else UPD_SELF = true;") || strings.Contains(h, "if (r !== 'busy') UPD_SELF = true;") || strings.Count(h, "else if (r) UPD_SELF = true;") != 2 {
		t.Error("index.html: senza risposta di goSelfUpdate (null) UPD_SELF non deve restare acceso")
	}
	for _, s := range []string{
		"if (r !== 'ok') { if (r) toast(r, 'var(--a4)'); await refreshS(); const ua = $('#updAuto'); if (ua) ua.checked = !!S.updAuto; }",
		"else if (r !== 'ok' && FB && FB.sending) { FB.sending = false;",
		"call('goGameTuneUndo', t.id).then(r => { if (r === 'busy') toast(",
	} {
		if !strings.Contains(h, s) {
			t.Errorf("index.html: manca %q", s)
		}
	}
	tel := c334Leggi(t, filepath.Join("ui", "telecomando.html"))
	if !strings.Contains(tel, "r >= 85 ? 'rovente' : (r >= 80 ? 'caldo' : '')") || !strings.Contains(tel, "r > 90 ? 'rovente' : (r > 80 ? 'caldo' : '')") ||
		strings.Count(tel, "livello(tp.g, true)") != 4 || strings.Contains(tel, "livello(tp.g)") || !strings.Contains(tel, "st.ping >= 100 ? 'caldo'") {
		t.Error("telecomando.html: soglie di caldo e ping uguali all'isola (scheda video 80/85, processore oltre 80/90, ping 100)")
	}
	dock := c334Leggi(t, filepath.Join("ui", "dock.html"))
	if !strings.Contains(dock, "const CALDO_CPU = 90, CALDO_GPU = 85;") || !strings.Contains(dock, "const AVVISO_GPU = 80;") || !strings.Contains(dock, "FZ.ping >= 100") {
		t.Error("dock.html: le soglie dell'isola sono cambiate: aggiorna anche telecomando.html (livello) e questo test")
	}
}
