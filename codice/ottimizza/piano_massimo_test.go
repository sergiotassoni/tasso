package ottimizza

import (
	"regexp"
	"testing"
)

func TestPianoAlMassimo(t *testing.T) {
	casi := []struct {
		guid, nome, ov string
		vuole          bool
	}{
		{"8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c", "", "", true},
		{"GUID combinazione per il risparmio di energia: e9a42b02-d5df-448d-aa00-03f14749eb61  (Prestazioni ottimali)", "", "", true},
		// Ryzen X3D: Bilanciato + modalità Prestazioni ottimali (prima: falso "non era più al massimo")
		{PianoBilanciato, "Bilanciato", OverlayMigliori, true},
		{"aaaaaaaa-0000-0000-0000-000000000000", "Höchstleistung", "", true},
		{"aaaaaaaa-0000-0000-0000-000000000000", "Ultimative Leistung", "", true},
		{"aaaaaaaa-0000-0000-0000-000000000000", "Performances optimales", "", true},
		{"aaaaaaaa-0000-0000-0000-000000000000", "Máximo rendimiento", "", true},
		{PianoBilanciato, "Ausbalanciert", OverlayNessuno, false},
		{PianoBilanciato, "Equilibrado", "", false},
	}
	for _, c := range casi {
		if got := PianoAlMassimo(c.guid, c.nome, c.ov); got != c.vuole {
			t.Errorf("PianoAlMassimo(%q, %q, %q) = %v, voglio %v", c.guid, c.nome, c.ov, got, c.vuole)
		}
	}
	re := regexp.MustCompile("(?i)" + RegexPianoMassimo())
	if !re.MatchString("Höchstleistung") || !re.MatchString(PianoMassime) || re.MatchString("Bilanciato") {
		t.Error("RegexPianoMassimo non va d'accordo con PianoAlMassimo")
	}
}
