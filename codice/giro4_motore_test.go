package main

import (
	"errors"
	"strings"
	"testing"
)

// Giro 4: niente "-0%" nel confronto del Boost. Giro 9: il giudizio è una frase sola (boostpiu.Giudizio)
// e i numeri veri sono nei dettagli: -6% sui medi è "nessuna differenza misurabile". 3.3.3 (P24, P91,
// test aggiornato apposta dal lotto B): il tipo è in "esito", la frase positiva parla di stabilità.
func TestFpsCompareSenzaMenoZero(t *testing.T) {
	a := &fpsResult{Game: "x", Avg: 100, Low1: 200, Hz: 144}
	b := &fpsResult{Game: "x", Avg: 94, Low1: 199, Hz: 144}
	o := fpsCompare(a, b)
	v := ""
	for _, x := range o {
		if s, ok := x.(string); ok {
			v += s
		}
	}
	if strings.Contains(v, "-0%") || o["esito"] != "uguale" || !strings.Contains(v, "Nessuna differenza misurabile") || o["dettagli"] != "Senza Boost: 100 FPS · Con Boost: 94 FPS" {
		t.Fatalf("confronto: %v", o)
	}
	if o := fpsCompare(&fpsResult{Game: "x", Avg: 150, Low1: 90, Hz: 144}, &fpsResult{Game: "x", Avg: 160.5, Low1: 105, Hz: 144}); o["esito"] != "aiuta" || o["verdict"] != "Il Boost aiuta: partita più fluida, meno cali." {
		t.Fatalf("cali +17%%: %v", o)
	}
}

// Giro 4: le parole di "accesso negato" e il proxy 407 riconosciuti.
func TestAccessoNegatoEProxy407(t *testing.T) {
	for _, m := range []string{"Set-ItemProperty : Access is denied", "Zugriff verweigert", "Accesso negato.", "UnauthorizedAccessException"} {
		if !accessoNegatoMsg(m) {
			t.Errorf("non riconosciuto: %q", m)
		}
	}
	if accessoNegatoMsg("Fatto: la stampante è stata impostata.") {
		t.Error("frase normale presa per accesso negato")
	}
	if !proxyChiedePassword(errors.New(`Get "https://x": Proxy Authentication Required`)) || !proxyChiedePassword(errors.New("risposta 407")) {
		t.Error("407 non riconosciuto")
	}
	if proxyChiedePassword(nil) || proxyChiedePassword(errors.New("dial tcp: timeout")) {
		t.Error("altri errori presi per 407")
	}
	if !strings.Contains(msgSenzaRete("controlla la connessione", errors.New("Proxy Authentication Required")), "proxy") {
		t.Error("msgSenzaRete non dice del proxy")
	}
}
