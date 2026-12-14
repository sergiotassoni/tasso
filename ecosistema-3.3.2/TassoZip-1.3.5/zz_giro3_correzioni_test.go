// Tasso Zip - comprime ed estrae i tuoi file.
// Copyright (C) 2026 Sergio Tassoni. Licenza GPL-3.0 (vedi LICENSE).

package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func pb(v bool) *bool { return &v }

// Giro 3, Z1: menu e doppio clic accesi da soli SOLO alla prima installazione. Chi aggiorna o
// reinstalla tiene la sua scelta (Sergio: gli aggiornamenti non cambiano le impostazioni).
func TestGiro3PrimeVociSoloUtentiNuovi(t *testing.T) {
	// chi è nuovo: niente cartella prima dell'avvio e niente nel registro
	if !utenteNuovo(false, false) {
		t.Fatal("PC pulito: deve essere un utente nuovo")
	}
	if utenteNuovo(true, false) {
		t.Fatal("cartella %LOCALAPPDATA%\\Tasso Zip già presente (aggiornamento o reinstallazione): non è nuovo")
	}
	if utenteNuovo(false, true) {
		t.Fatal("voci di Tasso Zip già nel registro: non è nuovo")
	}

	casi := []struct {
		nome                string
		scelta              *bool
		nuovo, segno, attiv bool
		accendi             bool
		salva               *bool
	}{
		{"prima installazione: si accende e si salva", nil, true, false, false, true, pb(true)},
		{"prima installazione, già acceso: niente da fare", nil, true, false, true, false, pb(true)},
		// Z1: aggiornamento da 1.3.2 con menu spento (niente impostazioni.json): resta spento
		{"aggiornamento, spento, mai salvato", nil, false, false, false, false, pb(false)},
		{"aggiornamento, acceso, mai salvato", nil, false, false, true, false, pb(true)},
		// chi aveva già 1.3.4 (segno presente) e poi ha spento: resta spento
		{"1.3.4 con segno, spento", nil, true, true, false, false, pb(false)},
		// scelta salvata: spento resta spento, sempre
		{"scelta spenta", pb(false), true, false, false, false, nil},
		{"scelta spenta, utente di prima", pb(false), false, true, false, false, nil},
		// scelta accesa ma la voce non c'è più (disinstallato e reinstallato): si rimette
		{"scelta accesa, voce sparita", pb(true), false, true, false, true, nil},
		{"scelta accesa, voce presente", pb(true), false, true, true, false, nil},
	}
	for _, c := range casi {
		acc, salva := vocePrimoAvvio(c.scelta, c.nuovo, c.segno, c.attiv)
		if acc != c.accendi {
			t.Errorf("%s: accendi=%v, atteso %v", c.nome, acc, c.accendi)
		}
		if (salva == nil) != (c.salva == nil) || salva != nil && *salva != *c.salva {
			t.Errorf("%s: salva=%v, atteso %v", c.nome, salva, c.salva)
		}
	}
}

// La scelta salvata ("menu", "doppioclic") resta nel file anche quando lo riscrive una versione
// che non conosce quei campi, e la conosce questa versione.
func TestGiro3SceltaVociNelFile(t *testing.T) {
	type vecchia struct {
		Lingua string `json:"lingua,omitempty"`
	}
	nuovo, _ := json.Marshal(vecchia{Lingua: "it"})
	out := unisciSconosciuti(nuovo, []byte(`{"lingua":"de","menu":false,"doppioclic":true}`), []string{"lingua"})
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil || m["menu"] != false || m["doppioclic"] != true {
		t.Fatalf("una versione vecchia perde la scelta: %s %v", out, err)
	}
	conosciuti := map[string]bool{}
	for _, c := range campiImpostazioni {
		conosciuti[c] = true
	}
	if !conosciuti["menu"] || !conosciuti["doppioclic"] {
		t.Fatal("menu e doppioclic devono essere campi conosciuti")
	}
}

// Giro 3, Z4: le variabili WEBVIEW2_* si tolgono (anche scritte in minuscolo), le altre no.
func TestGiro3VariabiliWebView2(t *testing.T) {
	env := []string{"PATH=C:\\Windows", "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9222",
		"webview2_browser_executable_folder=C:\\finto", "=C:=C:\\", "WEBVIEW=1", "MIO_WEBVIEW2_X=1",
		"WebView2_User_Data_Folder=C:\\x", "WEBVIEW2_RELEASE_CHANNEL_PREFERENCE=1"}
	got := variabiliWebView2(env)
	atteso := []string{"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "webview2_browser_executable_folder", "WebView2_User_Data_Folder", "WEBVIEW2_RELEASE_CHANNEL_PREFERENCE"}
	if len(got) != len(atteso) {
		t.Fatalf("%v", got)
	}
	for i := range got {
		if got[i] != atteso[i] {
			t.Fatalf("%v", got)
		}
	}
}

// Giro 3, Z9: il Cestino non prende mai OneDrive, né una cartella che contiene una cartella
// protetta (Desktop dentro OneDrive), senza badare a maiuscole e "\" finali.
func TestGiro3CestinoProtegge(t *testing.T) {
	vietate := []string{`C:\Users\Sergio\OneDrive`, `C:\Users\Sergio\OneDrive - Società\Desktop`, `C:\Users\Sergio\Saved Games`, `C:\Users\Sergio`}
	for _, p := range []string{`C:\Users\Sergio\OneDrive`, `c:\users\sergio\onedrive\`, `C:\Users\Sergio\OneDrive - Società`,
		`C:\Users\Sergio\Saved Games`, `C:\Users`, `C:\Users\Sergio`, `C:\`, ``} {
		if !protettoTra(p, vietate) {
			t.Errorf("%q deve essere protetta", p)
		}
	}
	for _, p := range []string{`C:\Users\Sergio\OneDrive\Foto vacanze`, `C:\Users\Sergio\OneDrive - Società\Desktop\vecchio.zip`,
		`C:\Users\Sergio\OneDriveX`, `D:\Dati`, `C:\Users\Sergio\Saved Games\gioco\salvataggio.dat`} {
		if protettoTra(p, vietate) {
			t.Errorf("%q non deve essere protetta", p)
		}
	}
}

// Giro 3, P3: Tasso.exe si avvia solo se è quello installato e firmato da Sergio Tassoni.
func TestGiro3FirmaDiTasso(t *testing.T) {
	// giro 4 (G4-07): solo il soggetto esatto del certificato vero
	for _, n := range []string{"Open Source Developer Sergio Tassoni", " Open Source Developer Sergio Tassoni "} {
		if !firmatarioDiTasso(n) {
			t.Errorf("%q deve essere il firmatario di Tasso", n)
		}
	}
	for _, n := range []string{"", "Sergio", "Sergio Tassoni", "Open Source Developer, Sergio Tassoni", "  sergio   TASSONI ", "Sergio Tassoni, Ecosistema",
		"Sergio Tassonix", "XSergio Tassoni", "Microsoft Corporation", "Tassoni Sergio"} {
		if firmatarioDiTasso(n) {
			t.Errorf("%q non è il firmatario di Tasso", n)
		}
	}
	sì := func(string) bool { return true }
	no := func(string) bool { return false }
	if tassoDaAvviare(`C:\Program Files\Tasso\Tasso.exe`, sì) != `C:\Program Files\Tasso\Tasso.exe` {
		t.Error("installato e firmato: si avvia")
	}
	if tassoDaAvviare(`C:\Program Files\Tasso\Tasso.exe`, no) != "" {
		t.Error("firma non valida: non si avvia (si apre la pagina per scaricarlo)")
	}
	if tassoDaAvviare("", sì) != "" || tassoDaAvviare(`C:\x\Tasso.exe`, nil) != "" {
		t.Error("senza installazione o senza controllo della firma: niente")
	}
}

// Giro 3, Z5: gli esiti (toast, errori) li legge l'Assistente vocale, gli interruttori hanno un
// nome, e c'è il contrasto elevato di Windows.
func TestGiro3PaginaAccessibile(t *testing.T) {
	b, err := os.ReadFile("ui/index.html")
	if err != nil {
		t.Fatal(err)
	}
	h := string(b)
	for _, s := range []string{`<div id="toast" role="status" aria-live="polite"`, `id="menu" aria-labelledby="menu-lbl"`, `id="menu-lbl"`,
		`id="assoc" aria-labelledby="assoc-lbl"`, `id="assoc-lbl"`, `id="e-testo" style="max-width:600px" role="alert"`, "@media (forced-colors:active)"} {
		if !strings.Contains(h, s) {
			t.Errorf("ui/index.html: manca %s", s)
		}
	}
}
