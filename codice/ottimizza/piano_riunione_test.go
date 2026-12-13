package ottimizza

import "testing"

// correzioni-3 (UFF3-01, caso E di Ufficio-3): con la Modalità riunione accesa Ottimizza tutto scriveva
// le impostazioni della batteria nel piano di prima della riunione anche quando a fine riunione resta
// quello messo dall'utente (o da una modalità di Tasso). Stessa regola di Fine-Riunione.
func TestPianoUtenteRiunione(t *testing.T) {
	const hp, bal, saver = "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c", "381b4222-f694-41f0-9685-ff5bb260df2e", "a1841308-3541-4fab-bc81-f71556f20b4a"
	ora := func(g string) func() string { return func() string { return g } }
	casi := []struct {
		nome       string
		plan       string
		conPT      bool
		pt, attivo string
		piano      string
		ignoto     bool
	}{
		{"riunione senza toccare il piano", bal, true, hp, hp, bal, false},
		{"E: l'utente ha messo Risparmio durante la riunione", bal, true, hp, saver, "", false},
		{"Tasso non l'aveva cambiato (batteria, ufficio, già al massimo)", bal, true, "", bal, "", false},
		{"una modalità di Tasso ha preso il piano (planTasso tolto)", bal, true, "", hp, "", false},
		{"piano di adesso non leggibile", bal, true, hp, "", "", true},
		{"file di prima senza planTasso: come prima", bal, false, "", saver, bal, false},
		{"piano vuoto nel file", "", true, hp, hp, "", false},
		{"piano non valido", "x", true, hp, hp, "", true},
		{"maiuscole di powercfg", "381B4222-F694-41F0-9685-FF5BB260DF2E", true, hp, "8C5E7FDA-E8BF-4A96-9A85-A6E23A8C635C", bal, false},
	}
	for _, c := range casi {
		p, ig := PianoUtenteRiunione(c.plan, c.conPT, c.pt, ora(c.attivo))
		if p != c.piano || ig != c.ignoto {
			t.Errorf("%s: piano %q ignoto %v, atteso %q %v", c.nome, p, ig, c.piano, c.ignoto)
		}
	}
}
