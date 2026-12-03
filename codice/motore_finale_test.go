package main

import "testing"

// Controllo finale 02/12 (coordinatore motore): funzioni pure, si provano anche senza un PC vero.

// goOpenURL: solo i posti di Tasso, mai un indirizzo qualsiasi o con pezzi nascosti.
func TestUrlDiTasso(t *testing.T) {
	si := []string{
		downloadURL,
		setupURL,
		"https://github.com/sergiotassoni/tasso/releases/latest",
		"https://sergiotassoni.github.io/tasso/",
		"https://raw.githubusercontent.com/sergiotassoni/tasso/main/VERSION",
	}
	no := []string{
		"http://github.com/sergiotassoni/tasso",
		"https://github.com/altro/tasso",
		"https://github.com.sito-finto.it/sergiotassoni/",
		"https://sergiotassoni.github.io/altro/",
		"https://utente:pw@github.com/sergiotassoni/tasso",
		"https://github.com:8443/sergiotassoni/tasso",
		`https://github.com/sergiotassoni/tasso" /separate`,
		"https://github.com/sergiotassoni/tasso\r\nX",
		"file:///C:/Windows/System32/cmd.exe",
		"https://github.com/sergiotassoni/../altro/tasso",
		"https://github.com/sergiotassoni/%2e%2e/altro/tasso",
		"https://github.com/sergiotassoni%2f..%2faltro/tasso",
		"https://sergiotassoni.github.io/tasso/../altro",
		"",
	}
	for _, u := range si {
		if !urlDiTasso(u) {
			t.Errorf("rifiutato un indirizzo di Tasso: %q", u)
		}
	}
	for _, u := range no {
		if urlDiTasso(u) {
			t.Errorf("accettato: %q", u)
		}
	}
}

// Energia: minuti arrotondati, 0 resta "mai", pochi secondi non diventano "mai".
func TestEnergiaMinuti(t *testing.T) {
	casi := map[int]int{0: 0, -5: 0, 20: 1, 29: 1, 30: 1, 60: 1, 89: 1, 90: 2, 119: 2, 600: 10, 18000: 300}
	for sec, atteso := range casi {
		if m := energiaMinuti(sec); m != atteso {
			t.Errorf("%d s = %d min, atteso %d", sec, m, atteso)
		}
	}
}

// Aggiornamento: la versione scritta dentro Tasso.exe.
func TestVersioneDentro(t *testing.T) {
	if v := versioneDentro([]byte("MZ...." + versioneNelFile + "....")); v != appVersion {
		t.Fatalf("letta %q, attesa %q", v, appVersion)
	}
	// il solo prefisso (quello usato per cercare) non è una versione
	if v := versioneDentro([]byte("MZ " + marcaVersione + " altro " + marcaVersione + "3.4;")); v != "3.4" {
		t.Fatalf("con il prefisso da solo: %q", v)
	}
	if v := versioneDentro([]byte("MZ un Tasso vecchio senza marca")); v != "" {
		t.Fatalf("Tasso senza marca: %q", v)
	}
	if v := versioneDentro([]byte(marcaVersione + "3.4;" + marcaVersione + "3.0;")); v != "" {
		t.Fatalf("due versioni diverse: %q", v)
	}
}
