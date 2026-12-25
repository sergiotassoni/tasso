package ottimizza

import (
	"testing"
	"time"
)

// Il caso del PC di Sergio: ultimo evento 100 a ottobre 2025, Ottimizza tutto il 18/12, sette accensioni dopo.
func TestAccensioneFerma(t *testing.T) {
	g := func(s string) time.Time {
		x, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	vecchia := []Accensione{{Ms: 30000, Inizio: g("2025-10-29 13:29")}}
	avvii := []time.Time{g("2026-12-24 16:53"), g("2026-12-20 01:17")}
	fatto, ora := g("2026-12-18 18:14"), g("2026-12-25 12:00")
	if !AccensioneFerma(vecchia, avvii, fatto, ora) {
		t.Error("riacceso senza misura: deve dirlo")
	}
	if !AccensioneFerma(vecchia, avvii, vecchia[0].Inizio, ora) {
		t.Error("prima misura: un tempo di ottobre 2025 non vale più")
	}
	if AccensioneFerma(append(vecchia, Accensione{Ms: 20000, Inizio: g("2026-12-20 01:17")}), avvii, fatto, ora) {
		t.Error("misurata: non è ferma")
	}
	if AccensioneFerma(vecchia, nil, fatto, ora) {
		t.Error("PC mai riacceso: si aspetta ancora")
	}
	if AccensioneFerma(vecchia, []time.Time{g("2026-12-25 11:50")}, fatto, ora) {
		t.Error("acceso da 10 minuti: Windows può ancora scriverlo")
	}
	u := Accensione{Ms: 20000, Inizio: g("2026-12-24 16:53")}
	if AccensioneFerma([]Accensione{u}, []time.Time{g("2026-12-24 16:53").Add(20 * time.Second)}, u.Inizio, ora) {
		t.Error("l'avvio della misura stessa non conta")
	}
	if x, ok := OraEvento(`<Event xmlns="http://schemas.microsoft.com/win/2004/08/events/event"><System><EventID>27</EventID><TimeCreated SystemTime="2026-12-24T15:53:38.1234567Z"/></System></Event>`); !ok || x.Hour() != 15 {
		t.Error("OraEvento", x, ok)
	}
}

func TestRisveglio(t *testing.T) {
	ev := func(n string) string {
		return `<Event><EventData><Data Name='BootType'>` + n + `</Data><Data Name='LoadOptions'> NOEXECUTE=OPTIN  FVEBOOT=2125824</Data></EventData></Event>`
	}
	for n, vuole := range map[string]bool{"0": false, "1": false, "2": true, "0x2": true, "20": false} {
		if Risveglio(ev(n)) != vuole {
			t.Errorf("BootType %s: Risveglio=%v", n, !vuole)
		}
	}
	if Risveglio("<Event/>") {
		t.Error("senza BootType conta come accensione")
	}
}
