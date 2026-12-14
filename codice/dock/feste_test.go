package dock

import (
	"testing"
	"time"
)

func giorno(a int, m time.Month, g int) time.Time { return time.Date(a, m, g, 12, 0, 0, 0, time.Local) }

func TestPasqua(t *testing.T) {
	// date note di Pasqua
	note := map[int]string{
		2000: "2000-04-23", 2008: "2008-03-23", 2011: "2011-04-24", 2019: "2019-04-21", 2024: "2024-03-31",
		2025: "2025-04-20", 2026: "2026-04-05", 2027: "2027-03-28", 2028: "2028-04-16", 2030: "2030-04-21",
		2038: "2038-04-25", 2285: "2285-03-22",
	}
	for a, d := range note {
		if g := Pasqua(a).Format("2006-01-02"); g != d {
			t.Errorf("Pasqua %d: %s, voglio %s", a, g, d)
		}
	}
}

func TestDateMobili(t *testing.T) {
	if g := FestaDellaMamma(2026).Format("2006-01-02"); g != "2026-05-10" {
		t.Errorf("mamma 2026: %s", g)
	}
	if g := FestaDellaMamma(2027).Format("2006-01-02"); g != "2027-05-09" {
		t.Errorf("mamma 2027: %s", g)
	}
	if g := FestaDellaMamma(2022).Format("2006-01-02"); g != "2022-05-08" { // 1 maggio di domenica
		t.Errorf("mamma 2022: %s", g)
	}
	gv, mt := Carnevale(2026) // Pasqua 5 aprile: giovedì grasso 12 febbraio, martedì grasso 17 febbraio
	if gv.Format("2006-01-02") != "2026-02-12" || mt.Format("2006-01-02") != "2026-02-17" {
		t.Errorf("carnevale 2026: %v %v", gv, mt)
	}
	if gv.Weekday() != time.Thursday || mt.Weekday() != time.Tuesday {
		t.Errorf("carnevale: giorni sbagliati %v %v", gv.Weekday(), mt.Weekday())
	}
	gv, mt = Carnevale(2027) // Pasqua 28 marzo: 4-9 febbraio
	if gv.Format("2006-01-02") != "2027-02-04" || mt.Format("2006-01-02") != "2027-02-09" {
		t.Errorf("carnevale 2027: %v %v", gv, mt)
	}
}

func TestFesta(t *testing.T) {
	casi := []struct {
		d    time.Time
		want string
	}{
		{giorno(2027, time.January, 1), "capodanno"},
		{giorno(2027, time.January, 6), "befana"},
		{giorno(2027, time.January, 7), ""},
		{giorno(2027, time.February, 14), "sanvalentino"},
		{giorno(2026, time.February, 11), ""},
		{giorno(2026, time.February, 12), "carnevale"},
		{giorno(2026, time.February, 17), "carnevale"},
		{giorno(2026, time.February, 18), ""}, // mercoledì delle ceneri
		{giorno(2027, time.March, 8), "donna"},
		{giorno(2011, time.March, 8), "donna"}, // anche se è carnevale (Pasqua 24 aprile 2011: 3-8 marzo)
		{giorno(2011, time.March, 7), "carnevale"},
		{giorno(2027, time.March, 19), "papa"},
		{giorno(2026, time.April, 5), "pasqua"},
		{giorno(2026, time.April, 6), "pasquetta"},
		{giorno(2011, time.April, 25), "pasquetta"}, // Pasquetta il 25 aprile
		{giorno(2027, time.April, 25), "liberazione"},
		{giorno(2027, time.May, 1), "lavoro"},
		{giorno(2026, time.May, 10), "mamma"},
		{giorno(2026, time.May, 3), ""},
		{giorno(2027, time.June, 2), "repubblica"},
		{giorno(2027, time.August, 15), "ferragosto"},
		{giorno(2026, time.October, 31), "halloween"},
		{giorno(2026, time.November, 1), "ognissanti"},
		{giorno(2026, time.December, 8), "immacolata"},
		{giorno(2026, time.December, 9), ""},
		{giorno(2026, time.December, 25), "natale"},
		{giorno(2026, time.December, 26), "santostefano"},
		{giorno(2026, time.December, 31), "sansilvestro"},
		{time.Date(2026, time.December, 31, 23, 59, 0, 0, time.Local), "sansilvestro"},
		{time.Date(2027, time.January, 1, 0, 0, 1, 0, time.Local), "capodanno"},
	}
	for _, c := range casi {
		if g := Festa(c.d); g != c.want {
			t.Errorf("%s: %q, voglio %q", c.d.Format("2006-01-02"), g, c.want)
		}
	}
}
