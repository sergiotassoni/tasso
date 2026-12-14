package main

import "testing"

// Un blocco lungo già cominciato non nasconde la riunione che viene dopo.
func TestAgendaProssimo(t *testing.T) {
	const ora, mezz = 10 * 3600, 24 * 3600
	l := []fzAppuntamento{
		{Titolo: "In sede", Inizio: 9 * 3600, Fine: 18 * 3600, Stato: 0},
		{Titolo: "Cliente", Inizio: 11 * 3600, Fine: 12 * 3600, Stato: 2},
	}
	if a, ok := agendaProssimo(l, ora, mezz); !ok || a.Titolo != "Cliente" {
		t.Fatalf("doveva essere Cliente: %+v", a)
	}
	// riunione vera in corso: vince lei
	l2 := append([]fzAppuntamento{{Titolo: "Call", Inizio: 9*3600 + 1800, Fine: 10*3600 + 1800, Stato: 2}}, l...)
	if a, _ := agendaProssimo(l2, ora, mezz); a.Titolo != "Call" {
		t.Fatalf("doveva essere Call: %+v", a)
	}
	// solo il blocco lungo: si mostra lui
	if a, ok := agendaProssimo(l[:1], ora, mezz); !ok || a.Titolo != "In sede" {
		t.Fatalf("doveva essere In sede: %+v", a)
	}
	// tutto il giorno, domani o finiti: niente
	if _, ok := agendaProssimo([]fzAppuntamento{{Inizio: 0, Fine: mezz, Tutto: true}, {Inizio: mezz + 1, Fine: mezz + 9}, {Inizio: 1, Fine: 2}}, ora, mezz); ok {
		t.Fatal("doveva essere vuota")
	}
}
