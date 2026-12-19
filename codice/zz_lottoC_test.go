package main

import (
	"strings"
	"testing"
)

// Lotto C (3.3.3): firme, ponte degli aggiornamenti, Portachiavi. Solo funzioni pure.

// C3B-N1: una firma "Valid" che arriva a un'autorità aggiunta solo dall'utente non basta.
func TestLottoCFirmaRadiceComputer(t *testing.T) {
	certum := []string{"CN=Certum Code Signing 2021 CA", "O=Asseco Data Systems S.A.", "C=PL"}
	sogg := "CN=Open Source Developer Sergio Tassoni, O=Open Source Developer, C=IT"
	cur := sigFull{sigInfo{Status: "Valid", Subject: sogg}, certum}
	nw := sigFull{sigInfo{Status: "Valid", Subject: sogg}, certum}
	if m := firmaAggDecisioneRadice(cur, nw, true); m != "" {
		t.Errorf("firma buona con radice del computer rifiutata: %s", m)
	}
	if m := firmaAggDecisioneRadice(cur, nw, false); m != msgRadiceUtente {
		t.Errorf("firma con radice dell'utente accettata o messaggio sbagliato: %q", m)
	}
	// le regole di prima restano: una firma non valida si rifiuta anche con la radice del computer
	if firmaAggDecisioneRadice(cur, sigFull{sigInfo{Status: "HashMismatch", Subject: sogg}, certum}, true) == "" {
		t.Error("firma non valida accettata")
	}
}

// P10: indirizzi delle Release e lettura dell'elenco Tasso.sha256.
func TestLottoCPonteRelease(t *testing.T) {
	if u := urlRelease("3.3.4", "Tasso.zip"); u != "https://github.com/sergiotassoni/tasso/releases/download/v3.3.4/Tasso.zip" {
		t.Errorf("urlRelease = %q", u)
	}
	for _, v := range []string{"", "3.3.4/../x", "3.3.4?a", "v3.3.4", "3..4", "3.3.4 ", "1.2.3.4.5.6.7.8.9.10.11"} {
		if u := urlRelease(v, "Tasso.zip"); u != "" {
			t.Errorf("urlRelease(%q) = %q, voglio vuoto", v, u)
		}
	}
	if urlRelease("3.3.4", "../x") != "" || urlRelease("3.3.4", "a?b") != "" {
		t.Error("nome di file strano accettato")
	}
	sha := strings.Repeat("ab", 32)
	if s, v, ok := leggiElencoTasso([]byte(sha + "  Tasso.zip  3.3.4\r\n")); !ok || s != sha || v != "3.3.4" {
		t.Errorf("elenco buono non letto: %q %q %v", s, v, ok)
	}
	for _, b := range []string{
		sha + "  Tasso.zip",             // senza versione: dalla Release non so da dove scaricare
		sha + "  Altro.zip  3.3.4",      // altro file
		"xyz  Tasso.zip  3.3.4",         // impronta strana
		sha[:62] + "  Tasso.zip  3.3.4", // impronta corta
		sha + "  Tasso.zip  3.3.4-prova",
		"<html>Not Found</html>",
		"",
	} {
		if _, _, ok := leggiElencoTasso([]byte(b)); ok {
			t.Errorf("elenco strano accettato: %q", b)
		}
	}
	if !urlDiTasso(urlRelease("3.3.4", "TassoSetup.exe")) {
		t.Error("l'indirizzo della Release non si apre con il collegamento \"scarica a mano\"")
	}
}

// C3A-N9: password famose o a sequenza al massimo "media".
func TestLottoCPasswordPrevedibili(t *testing.T) {
	for _, pw := range []string{"Password123456", "Password123456!", "Qwerty12345678", "Abcdefghijklmn", "123456789012345", "Tasso123456789"} {
		if pwStrength(pw) == 2 {
			t.Errorf("%q risulta forte", pw)
		}
	}
	for _, pw := range []string{"vX7#pQ2!mZ9@kL", "Gatto-Lampada-Nuvola-42"} {
		if pwStrength(pw) != 2 {
			t.Errorf("%q non risulta più forte", pw)
		}
	}
}

// P69: il punto in più alla fine di un nome utente che sembra un'email.
func TestLottoCPuntoInPiu(t *testing.T) {
	for _, u := range []string{"mario@gmail.com.", "mario@gmail.com,", " mario@libero.it. "} {
		if !utentePuntoInPiu(u) {
			t.Errorf("%q non segnalato", u)
		}
	}
	for _, u := range []string{"mario@gmail.com", "mario.", "Mario Rossi", ""} {
		if utentePuntoInPiu(u) {
			t.Errorf("%q segnalato", u)
		}
	}
}

// G8-N12: quando la finestra "Salva questo account" si chiude da sola.
func TestLottoCSalvaSiChiude(t *testing.T) {
	const sv, top, altra = 10, 20, 30
	if svDaChiudere(sv, sv, top, true) || svDaChiudere(top, sv, top, true) {
		t.Error("chiusa con la finestrella o la pagina davanti")
	}
	if !svDaChiudere(altra, sv, top, true) || !svDaChiudere(0, sv, top, true) {
		t.Error("non chiusa con un'altra finestra davanti")
	}
	if !svDaChiudere(sv, sv, top, false) {
		t.Error("non chiusa con il portachiavi chiuso")
	}
}
