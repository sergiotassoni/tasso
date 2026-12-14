package modipc

import (
	"strings"
	"testing"
)

func TestBlocco(t *testing.T) {
	casi := []struct {
		id   string
		s    Stato
		vuoi string
	}{
		{"film", Stato{}, ""},
		{"gaming", Stato{}, ""},
		{"xyz", Stato{}, MsgSconosciuta},
		{"originale", Stato{}, MsgSconosciuta}, // "originale" non si sceglie: la rimette solo il Boost
		{"film", Stato{Spento: true}, MsgSpento},
		{"film", Stato{Prova: "Test Boost in corso"}, "Test Boost in corso"},
		{"film", Stato{Riunione: true}, MsgRiunione},
		{"gaming", Stato{Ufficio: true}, MsgUfficio},
		{"fps", Stato{Ufficio: true}, MsgUfficio},
		{"silenzioso", Stato{Ufficio: true}, ""},
		{"normale", Stato{Ufficio: true}, ""},
		{"film", Stato{InCorso: "gaming"}, MsgInCorso},
		// l'ordine: spento prima di tutto il resto
		{"gaming", Stato{Spento: true, Ufficio: true, Riunione: true, Prova: "x"}, MsgSpento},
		{"gaming", Stato{Ufficio: true, Riunione: true}, MsgRiunione},
	}
	for _, c := range casi {
		if g := Blocco(c.id, c.s); g != c.vuoi {
			t.Errorf("Blocco(%q, %+v) = %q, voglio %q", c.id, c.s, g, c.vuoi)
		}
	}
}

func TestVisibili(t *testing.T) {
	ids := func(l []Modo) (s string) {
		for _, m := range l {
			s += m.ID + " "
		}
		return
	}
	if g := ids(Visibili(false, "normale")); g != "normale gaming fps film silenzioso " {
		t.Errorf("Gaming: %q", g)
	}
	if g := ids(Visibili(true, "normale")); g != "normale film silenzioso " {
		t.Errorf("Ufficio: %q", g)
	}
	if g := ids(Visibili(true, "fps")); g != "normale fps film silenzioso " {
		t.Errorf("Ufficio con FPS acceso: %q", g)
	}
	if len(Tutti) != 5 || Nome("silenzioso") != "Silenziosa" || Nome("x") != "" {
		t.Error("elenco delle modalità cambiato")
	}
}

// Giro 12 (G12-02): con il Boost acceso le modalità che non sono per giocare si mettono spegnendo prima il
// Boost; se il Boost non si può spegnere (Test Boost in corso) il messaggio lo dice e la modalità non cambia.
func TestG12BoostAcceso(t *testing.T) {
	casi := []struct {
		id     string
		s      Stato
		blocco string
		spegni bool
	}{
		{"silenzioso", Stato{Boost: true}, "", true},
		{"film", Stato{Boost: true}, "", true},
		{"normale", Stato{Boost: true}, "", true},
		{"gaming", Stato{Boost: true}, "", false}, // Gaming va d'accordo con il Boost: resta
		{"fps", Stato{Boost: true}, "", false},
		{"silenzioso", Stato{}, "", false},
		{"silenzioso", Stato{Boost: true, Prova: "Test in corso"}, MsgBoostAcceso, false},
		{"gaming", Stato{Boost: true, Prova: "Test in corso"}, "Test in corso", false},
		{"silenzioso", Stato{Prova: "Test in corso"}, "Test in corso", false},
		{"silenzioso", Stato{Boost: true, Spento: true}, MsgSpento, false},
		{"silenzioso", Stato{Boost: true, Riunione: true}, MsgRiunione, false},
		{"silenzioso", Stato{Boost: true, InCorso: "film"}, MsgInCorso, false},
		{"xyz", Stato{Boost: true}, MsgSconosciuta, false},
	}
	for _, c := range casi {
		if g := Blocco(c.id, c.s); g != c.blocco {
			t.Errorf("Blocco(%q, %+v) = %q, voglio %q", c.id, c.s, g, c.blocco)
		}
		if g := SpegniPrimaIlBoost(c.id, c.s); g != c.spegni {
			t.Errorf("SpegniPrimaIlBoost(%q, %+v) = %v, voglio %v", c.id, c.s, g, c.spegni)
		}
	}
	if !strings.Contains(MsgBoostSpento, "{0}") || !strings.Contains(MsgBoostAcceso, "Rimetti com'era") {
		t.Error("messaggi del Boost cambiati")
	}
}

// Giro 12 (G12-02, fratello boost.go:727): spegnendo il Boost la modalità di prima torna solo se quella di
// adesso è ancora quella del Boost; con "sempre" solo se è ancora quella di prima (mai sopra una scelta tua).
func TestG12RimettiDopoBoost(t *testing.T) {
	casi := []struct {
		cur, target, prev string
		sempre            bool
		vuoi              bool
	}{
		{"gaming", "", "normale", false, true},
		{"silenzioso", "", "normale", false, false},
		{"fps", "fps", "normale", false, true},
		{"normale", "", "normale", true, true},     // Gaming partita a metà: rimetto quella di prima
		{"silenzioso", "", "normale", true, false}, // l'hai scelta tu nel frattempo: resta
		{"film", "", "silenzioso", true, false},
		{"gaming", "", "normale", true, true},
		{"gaming", "", "", false, false},
	}
	for _, c := range casi {
		if g := RimettiDopoBoost(c.cur, c.target, c.prev, c.sempre); g != c.vuoi {
			t.Errorf("RimettiDopoBoost(%q,%q,%q,%v) = %v, voglio %v", c.cur, c.target, c.prev, c.sempre, g, c.vuoi)
		}
	}
}

// Giro 12 (G12-02, fratello extras.go:gameTick): cambiando gioco la modalità gioco automatica non toglie
// una modalità scelta a mano.
func TestG12GiocoNuovoCambia(t *testing.T) {
	casi := []struct {
		cur, target, vecchio, prima string
		aMano                       bool
		vuoi                        bool
	}{
		{"gaming", "fps", "gaming", "normale", false, true},      // ancora quella della partita
		{"silenzioso", "fps", "gaming", "normale", false, false}, // cambiata nel frattempo
		{"silenzioso", "gaming", "fps", "normale", true, false},  // scelta a mano
		{"normale", "fps", "", "", false, true},                  // la partita non aveva cambiato niente
		{"normale", "fps", "", "", true, false},                  // ma l'hai scelta tu durante la partita
		{"fps", "fps", "gaming", "normale", false, false},        // già giusta
		{"fps", "gaming", "fps", "normale", false, true},
	}
	for _, c := range casi {
		if g := GiocoNuovoCambia(c.cur, c.target, c.vecchio, c.prima, c.aMano); g != c.vuoi {
			t.Errorf("GiocoNuovoCambia(%+v) = %v, voglio %v", c, g, c.vuoi)
		}
	}
}
