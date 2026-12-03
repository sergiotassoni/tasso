package main

import (
	"errors"
	"strings"
	"testing"
)

// Giro 4: niente "-0%" nel confronto del Boost (1% low da 200 a 199 = -0,5 → "-1%").
func TestFpsCompareSenzaMenoZero(t *testing.T) {
	a := &fpsResult{Game: "x", Avg: 100, Low1: 200}
	b := &fpsResult{Game: "x", Avg: 94, Low1: 199}
	o := fpsCompare(a, b)
	v := ""
	for _, x := range o {
		if s, ok := x.(string); ok {
			v += s
		}
	}
	if strings.Contains(v, "-0%") || !strings.Contains(v, "-1%") {
		t.Fatalf("verdetto: %q", v)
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
