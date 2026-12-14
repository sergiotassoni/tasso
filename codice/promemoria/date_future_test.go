package promemoria

import (
	"strconv"
	"testing"
	"time"
)

// G7-04: date e ore salvate nel futuro (orologio avanti) valgono come adesso e si salvano corrette.
func TestG7OraNonFutura(t *testing.T) {
	ora := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		in    time.Time
		out   time.Time
		cambi bool
	}{
		{time.Time{}, time.Time{}, false},
		{ora.Add(-time.Hour), ora.Add(-time.Hour), false},
		{ora, ora, false},
		{ora.Add(time.Second), ora, true},
		{ora.AddDate(0, 6, 0), ora, true},
	} {
		if got, ch := OraNonFutura(c.in, ora); !got.Equal(c.out) || ch != c.cambi {
			t.Errorf("OraNonFutura(%v) = %v %v", c.in, got, ch)
		}
	}
	for _, c := range []struct {
		in, out int64
		cambi   bool
	}{{0, 0, false}, {-5, -5, false}, {ora.Unix() - 10, ora.Unix() - 10, false}, {ora.Unix(), ora.Unix(), false}, {ora.Unix() + 1, ora.Unix(), true}, {ora.AddDate(1, 0, 0).Unix(), ora.Unix(), true}} {
		if got, ch := UnixNonFutura(c.in, ora); got != c.out || ch != c.cambi {
			t.Errorf("UnixNonFutura(%d) = %d %v", c.in, got, ch)
		}
	}
}

func TestG7EcoTentata(t *testing.T) {
	ora := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	const sha = "abc"
	g := 24 * time.Hour
	u := func(x time.Time) string { return sha + "|" + strconv.FormatInt(x.Unix(), 10) }
	casi := []struct {
		nome, salvata string
		tentata       bool
		nuova         string
	}{
		{"vuota", "", false, ""},
		{"rovinata", "abc|x", false, ""},
		{"altro installatore", "def|" + strconv.FormatInt(ora.Unix(), 10), false, ""},
		{"un'ora fa", u(ora.Add(-time.Hour)), true, ""},
		{"25 ore fa", u(ora.Add(-25 * time.Hour)), false, ""},
		{"3 mesi nel futuro", u(ora.AddDate(0, 3, 0)), true, u(ora)},
		{"un minuto nel futuro", u(ora.Add(time.Minute)), true, u(ora)},
	}
	for _, c := range casi {
		tt, n := EcoTentata(c.salvata, sha, ora, g)
		if tt != c.tentata || n != c.nuova {
			t.Errorf("%s: tentata=%v nuova=%q", c.nome, tt, n)
		}
	}
	// prima del giro 7 un tentativo salvato 3 mesi avanti bloccava per 3 mesi: adesso, salvato corretto,
	// il giorno dopo si riprova
	_, n := EcoTentata(u(ora.AddDate(0, 3, 0)), sha, ora, g)
	if tt, _ := EcoTentata(n, sha, ora.Add(25*time.Hour), g); tt {
		t.Error("il giorno dopo deve riprovare")
	}
	if tt, _ := EcoTentata(n, sha, ora.Add(23*time.Hour), g); !tt {
		t.Error("prima di un giorno non deve riprovare")
	}
}
