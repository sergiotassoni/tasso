package promemoria

import (
	"testing"
	"time"
)

func TestDovuto(t *testing.T) {
	oggi := time.Date(2027, 3, 10, 15, 0, 0, 0, time.Local)
	casi := []struct {
		ultimo, dal string
		mai         bool
		voglio      bool
	}{
		{"", "2027-03-01", false, true},            // 9 giorni dopo l'aggiornamento, mai visto
		{"", "2027-03-04", false, false},           // solo 6 giorni dopo
		{"", "2027-03-03", false, true},            // 7 giorni giusti
		{"", "", false, false},                     // data dell'installazione sconosciuta
		{"", "rotta", false, false},                // data rovinata
		{"2027-01-09", "2026-12-01", false, true},  // 60 giorni dall'ultimo
		{"2027-01-10", "2026-12-01", false, false}, // 59 giorni
		{"2027-01-01", "2026-12-01", true, false},  // "Non mostrarlo più"
		{"2027-05-01", "2026-12-01", false, false}, // ultimo nel futuro (orologio spostato): niente
		{"2026-01-01", "2027-03-08", false, false}, // aggiornato da 2 giorni: aspetta
		{"rotta", "2027-01-01", false, true},       // ultimo rovinato: come mai visto
	}
	for _, c := range casi {
		if got := Dovuto(c.ultimo, c.dal, c.mai, oggi); got != c.voglio {
			t.Errorf("Dovuto(%q, %q, %v) = %v, voglio %v", c.ultimo, c.dal, c.mai, got, c.voglio)
		}
	}
	if Oggi(oggi) != "2027-03-10" {
		t.Error("Oggi")
	}
}
