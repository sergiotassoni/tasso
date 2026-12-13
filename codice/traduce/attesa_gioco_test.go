package traduce

import "testing"

func TestFinestraComePrima(t *testing.T) {
	casi := []struct {
		exe    string
		nostra bool
		ok     bool
	}{
		{"League of Legends.exe", false, true}, // gioco non riconosciuto: vale come prima
		{"game.exe", false, true},
		{"tasso.exe", true, false}, // Tasso stesso
		{"", false, false},         // nessuna finestra
		{"explorer.exe", false, false},
		{"Explorer.EXE", false, false}, // desktop: mai
		{"StartMenuExperienceHost.exe", false, false},
	}
	for _, c := range casi {
		if g := finestraComePrima(c.exe, c.nostra); g != c.ok {
			t.Errorf("finestraComePrima(%q, %v) = %v, atteso %v", c.exe, c.nostra, g, c.ok)
		}
	}
}
