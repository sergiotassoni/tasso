package main

// Test della squadra del giro 4 (collaudo/giro4/prove/test-miei), adattati alla correzione G4-07.

import "testing"

// Il nome VERO del certificato Certum della 3.3.1 pubblicata (estratto da TassoSetup.exe e da
// Tasso.exe con openssl): CN = "Open Source Developer Sergio Tassoni", O = "Open Source Developer".
// giro 4 (G4-07): adesso vale solo il nome esatto (prima bastava "Sergio Tassoni" come parole intere).
func TestG4FirmatarioVero(t *testing.T) {
	si := []string{"Open Source Developer Sergio Tassoni", " Open Source Developer Sergio Tassoni "}
	no := []string{"Open Source Developer", "", "Sergio Tassoni", "SERGIO TASSONI", " Open  Source Developer   Sergio Tassoni ", "Open Source Developer, Sergio Tassoni",
		"Sergio Tassonix", "XSergio Tassoni", "Sergio  Tassoni2", "Sergio", "Tassoni Sergio", "Sergio-Tassoni", "Sergio Tassoni Fake"}
	for _, n := range si {
		if !firmatarioDiTasso(n) {
			t.Errorf("deve accettare %q", n)
		}
	}
	for _, n := range no {
		if firmatarioDiTasso(n) {
			t.Errorf("non deve accettare %q", n)
		}
	}
	if tassoDaAvviare(`C:\Program Files\Tasso\Tasso.exe`, func(string) bool { return false }) != "" || tassoDaAvviare("", func(string) bool { return true }) != "" || tassoDaAvviare("x", nil) != "" {
		t.Error("tassoDaAvviare")
	}
}

// Z1: tutti i casi dell'aggiornamento
func TestG4VociPrimoAvvio(t *testing.T) {
	v, f := true, false
	type caso struct {
		nome                   string
		scelta                 *bool
		cartella, segni, segno bool
		attivo                 bool
		accendi                bool
		salva                  *bool
	}
	casi := []caso{
		{"PC pulito, primo avvio", nil, false, false, false, false, true, &v},
		{"utente 1.3.2 con menu spento (cartella c'era)", nil, true, false, false, false, false, &f},
		{"utente 1.3.2 con menu acceso", nil, true, true, false, true, false, &v},
		{"utente 1.3.4 (segno) che aveva spento", nil, true, false, true, false, false, &f},
		{"scelta spenta salvata, voce spenta", &f, true, false, true, false, false, nil},
		{"scelta spenta salvata, voce accesa da fuori", &f, true, true, true, true, false, nil},
		{"scelta accesa, disinstallato e reinstallato", &v, true, false, true, false, true, nil},
		{"scelta accesa e voce accesa", &v, true, true, true, true, false, nil},
		{"cartella tolta ma registro rimasto", nil, false, true, false, true, false, &v},
		{"cartella tolta, registro tolto, segno no (togli i miei dati)", nil, false, false, false, false, true, &v},
	}
	for _, c := range casi {
		nuovo := utenteNuovo(c.cartella, c.segni)
		acc, sal := vocePrimoAvvio(c.scelta, nuovo, c.segno, c.attivo)
		ok := acc == c.accendi && ((sal == nil) == (c.salva == nil)) && (sal == nil || *sal == *c.salva)
		if !ok {
			t.Errorf("%s: accendi=%v salva=%v", c.nome, acc, sal)
		}
	}
}

func TestG4CestinoProtegge(t *testing.T) {
	vietate := []string{`C:\Users\Bob\OneDrive`, `C:\Users\Bob\OneDrive\Desktop`, `C:\Users\Bob`, `D:\OneDrive - Ditta`}
	si := []string{`C:\Users\Bob\OneDrive`, `c:\users\bob\onedrive\`, `C:\Users`, `C:\`, `C:`, `D:\`, `D:\OneDrive - Ditta`, ``, `C:/Users/Bob/OneDrive`}
	no := []string{`C:\Users\Bob\OneDrive\Desktop\foto.jpg`, `C:\Users\Bob\Downloads\x.zip`, `D:\OneDrive - Ditta\progetto`, `C:\Users\Bobby`, `D:\OneDrive - Ditta2`}
	for _, p := range si {
		if !protettoTra(p, vietate) {
			t.Errorf("deve proteggere %q", p)
		}
	}
	for _, p := range no {
		if protettoTra(p, vietate) {
			t.Errorf("non deve proteggere %q", p)
		}
	}
}

func TestG4WebView2Env(t *testing.T) {
	got := variabiliWebView2([]string{"WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9222", "webview2_user_data_folder=x", "WebView2_Browser_Executable_Folder=y", "PATH=x", "=C:=C:\\", "XWEBVIEW2_A=1", "WEBVIEW2_=1"})
	if len(got) != 4 {
		t.Errorf("trovate %q", got)
	}
}
