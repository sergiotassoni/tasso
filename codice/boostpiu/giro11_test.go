package boostpiu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Giro 11 (G11-01), il test della squadra nuova: "Rimetti tutto com'era" / Ufficio durante la misura CON
// con il Boost acceso a mano prima del test. Prima: il test si annullava e lo RIACCENDEVA. Adesso: no.
func TestG11AnnullatoRiaccende(t *testing.T) {
	prima := ProvaPrima{Mano: true}
	toccata := ProvaToccata(true, false, false) // CON: il Boost è stato spento da qualcuno
	for _, fermo := range []ProvaFermo{ProvaLibera, FermoRimettiTutto, FermoUfficio, FermoTogliTasso, FermoSpento} {
		accendi, _ := ProvaRimetti(prima, false, toccata, fermo)
		if !toccata || accendi {
			t.Errorf("fermo=%d toccata=%v -> accendi=%v: dopo \"Rimetti tutto com'era\"/Ufficio il test riaccende il Boost", fermo, toccata, accendi)
		}
	}
}

// g11Fase: le fasi del Test Boost, con com'è il Boost a mano in quel momento (prima = acceso a mano
// prima del test).
type g11Fase struct {
	nome      string
	con       bool // dopo la fase il test controlla una misura CON
	toccaGia  bool // il test ha già toccato il Boost (dopo l'attesa del gioco)
	accesoDal func(prima bool) bool
}

var g11Fasi = []g11Fase{
	{"attesa gioco", false, false, func(prima bool) bool { return prima }}, // il test non ha ancora toccato niente
	{"misura senza", false, true, func(bool) bool { return false }},        // spento dal test
	{"riscaldamento", true, true, func(bool) bool { return true }},         // acceso dal test
	{"misura con", true, true, func(bool) bool { return true }},
}

// g11Evento: cosa succede da fuori durante una fase.
type g11Evento struct {
	nome    string
	fermo   ProvaFermo
	spegne  bool // l'evento spegne lui il Boost
	ufficio bool // dopo l'evento Tasso è in Ufficio
	spento  bool // dopo l'evento Tasso è spento
}

var g11Eventi = []g11Evento{
	{"Rimetti tutto com'era", FermoRimettiTutto, true, false, false},
	{"Togli Tasso", FermoTogliTasso, true, false, false},
	{"Ufficio", FermoUfficio, true, true, false},
	{"Tasso spento", FermoSpento, false, false, true},
}

// g11Simula: il Test Boost (boost_prova.go) ridotto alle sue decisioni. Torna Boost alla fine,
// se il test l'ha acceso da sé dopo l'evento, e la frase mostrata.
func g11Simula(f g11Fase, e g11Evento, prima bool) (acceso, riacceso bool, msg string) {
	acceso = f.accesoDal(prima)
	if e.spegne {
		acceso = false
	}
	msg = MsgProvaFermo(e.fermo) // il test si ferma subito con la frase del motivo
	if !f.toccaGia {
		return acceso, false, msg // attesa del gioco: niente da rimettere
	}
	accendi, spegni := ProvaRimetti(ProvaPrima{Mano: prima}, acceso, false, e.fermo)
	if accendi && ProvaPuoAccendere(e.fermo, e.spento, e.ufficio, false) {
		return true, true, msg
	}
	if spegni {
		acceso = false
	}
	return acceso, false, msg
}

// Giro 11 (G11-01): tabella fase × evento × Boost di prima → stato finale e frase.
func TestG11TabellaFasiEventi(t *testing.T) {
	type atteso struct {
		acceso  bool
		ufficio bool
		frase   string // un pezzo della frase
	}
	frasi := map[ProvaFermo]string{
		FermoRimettiTutto: "rimesso tutto com'era",
		FermoTogliTasso:   "togliendo Tasso",
		FermoUfficio:      "modalità Ufficio",
		FermoSpento:       "hai spento Tasso",
	}
	n := 0
	for _, f := range g11Fasi {
		for _, e := range g11Eventi {
			for _, prima := range []bool{false, true} {
				var w atteso
				w.ufficio = e.ufficio
				w.frase = frasi[e.fermo]
				switch {
				case e.spegne: // Rimetti tutto, Togli Tasso, Ufficio: sempre spento
					w.acceso = false
				case !f.toccaGia: // Tasso spento durante l'attesa: il Boost resta com'era
					w.acceso = prima
				case f.con: // Tasso spento a Boost acceso dal test: resta solo se era acceso prima del test
					w.acceso = prima
				default: // Tasso spento durante la misura senza: resta spento, mai riacceso
					w.acceso = false
				}
				acceso, riacceso, msg := g11Simula(f, e, prima)
				n++
				if riacceso {
					t.Errorf("%s + %s (prima %v): il test ha riacceso il Boost", f.nome, e.nome, prima)
				}
				if acceso != w.acceso {
					t.Errorf("%s + %s (prima %v): Boost acceso=%v, atteso %v", f.nome, e.nome, prima, acceso, w.acceso)
				}
				if acceso && w.ufficio {
					t.Errorf("%s + %s: Boost acceso in Ufficio", f.nome, e.nome)
				}
				if !strings.HasPrefix(msg, "Test annullato: ") || !strings.Contains(msg, w.frase) {
					t.Errorf("%s + %s: frase %q", f.nome, e.nome, msg)
				}
				t.Logf("%-14s | %-22s | prima %-5v -> Boost acceso=%-5v Ufficio=%-5v | %s", f.nome, e.nome, prima, acceso, w.ufficio, msg)
			}
		}
	}
	if n != 4*4*2 {
		t.Fatalf("casi %d", n)
	}
}

// Giro 11 (G11-01): ProvaRimetti con il Boost toccato o il test fermato non dice MAI "accendi".
func TestG11ProvaRimettiMaiRiaccende(t *testing.T) {
	for _, mano := range []bool{false, true} {
		for _, partita := range []bool{false, true} {
			for _, ora := range []bool{false, true} {
				for _, toccata := range []bool{false, true} {
					for f := ProvaLibera; f <= FermoSpento; f++ {
						a, s := ProvaRimetti(ProvaPrima{Mano: mano, Partita: partita}, ora, toccata, f)
						if (toccata || f != ProvaLibera) && a {
							t.Errorf("mano=%v partita=%v ora=%v toccata=%v fermo=%d: accendi", mano, partita, ora, toccata, f)
						}
						if a && s {
							t.Errorf("accendi e spegni insieme")
						}
						if (f == FermoRimettiTutto || f == FermoTogliTasso || f == FermoUfficio) && s != ora {
							t.Errorf("fermo=%d ora=%v: spegni=%v (il Boost deve restare spento)", f, ora, s)
						}
						if toccata && f == ProvaLibera && (a || s) {
							t.Errorf("toccato da altri: si lascia com'è (a=%v s=%v)", a, s)
						}
					}
				}
			}
		}
	}
	// Libero e senza tocchi: come prima del giro 11 (si rimette com'era)
	if a, _ := ProvaRimetti(ProvaPrima{Mano: true}, false, false, ProvaLibera); !a {
		t.Error("annullato per un altro motivo (gioco chiuso): il Boost acceso a mano deve tornare acceso")
	}
}

// Giro 11 (G11-01): il test accende il Boost solo se libero, Tasso acceso, in Gaming e nessun tocco.
func TestG11ProvaPuoAccendere(t *testing.T) {
	for f := ProvaLibera; f <= FermoSpento; f++ {
		for _, paused := range []bool{false, true} {
			for _, uff := range []bool{false, true} {
				for _, toccata := range []bool{false, true} {
					want := f == ProvaLibera && !paused && !uff && !toccata
					if got := ProvaPuoAccendere(f, paused, uff, toccata); got != want {
						t.Errorf("fermo=%d paused=%v ufficio=%v toccata=%v: %v", f, paused, uff, toccata, got)
					}
				}
			}
		}
	}
	if MsgProvaFermo(ProvaLibera) != "" {
		t.Error("ProvaLibera senza frase")
	}
	for f := FermoRimettiTutto; f <= FermoSpento; f++ {
		if !strings.HasPrefix(MsgProvaFermo(f), "Test annullato: ") {
			t.Errorf("fermo=%d: %q", f, MsgProvaFermo(f))
		}
	}
}

// Giro 11 (G11-01), caccia ai fratelli nel codice di Tasso (il pacchetto principale si prova solo su
// Windows): ogni accensione del test passa da provaPuoAccendere; le attese e le misure si fermano;
// "Rimetti tutto com'era", Togli Tasso, Ufficio e Tasso spento fermano il test PRIMA di toccare il Boost;
// boostOnOK rifiuta in Ufficio.
func TestG11CodiceTestBoostFermato(t *testing.T) {
	leggi := func(f string) string {
		b, err := os.ReadFile(filepath.Join("..", f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	corpo := func(s, inizio string) string {
		i := strings.Index(s, inizio)
		if i < 0 {
			t.Fatalf("non trovo %q", inizio)
		}
		s = s[i:]
		if j := strings.Index(s[1:], "\nfunc "); j >= 0 {
			s = s[:j+1]
		}
		return s
	}
	pr := leggi("boost_prova.go")
	// ogni boostOnOK() del test ha un provaPuoAccendere( prima (dopo il boostOnOK precedente)
	// 3.3.3 (P24): nel test l'accensione è boostOnProva() (solo le parti che valgono subito)
	for fn, acc := range map[string]string{"func boostProva()": "boostOnProva()", "func provaRimetti(": "boostOnOK()"} {
		c := corpo(pr, fn)
		pezzi := strings.Split(c, acc)
		if len(pezzi) < 2 {
			t.Errorf("%s: niente boostOnOK", fn)
		}
		for i := 0; i < len(pezzi)-1; i++ {
			if !strings.Contains(pezzi[i], "provaPuoAccendere(") {
				t.Errorf("%s: boostOnOK n.%d senza provaPuoAccendere prima", fn, i+1)
			}
		}
	}
	bp := corpo(pr, "func boostProva()")
	if strings.Contains(bp, "fpsMeasure(") || strings.Count(bp, "fpsMeasureCtx(ctx,") != 1 { // 3.3.3: un ciclo di 4 giri
		t.Error("le due misure del test devono potersi fermare (fpsMeasureCtx con ctx)")
	}
	if strings.Contains(bp, "time.Sleep(") {
		t.Error("boostProva: un'attesa che non si ferma (time.Sleep)")
	}
	if strings.Count(bp, "if fermato() {") < 4 {
		t.Error("boostProva: manca il controllo del fermo dopo attese/misure/accensione")
	}
	if !strings.Contains(corpo(pr, "func provaRimetti("), "boostpiu.ProvaRimetti(prima, acceso, toccata, fermo)") {
		t.Error("provaRimetti non passa toccata e fermo")
	}
	// chi ferma il test, prima di toccare il Boost
	casi := []struct{ file, fn, ferma, dopo string }{
		{"restore.go", "func restoreOriginalDentro(", "provaFermaPerRimettiTutto()", "boostOff(true)"},
		{"uninstall.go", "autoClickStop()\n\t// giro 11 (G11-01)", "provaFermaPerTogliTasso()", "boostOff(true)"},
		{"main.go", "func lookChanged(", "provaFermaPerUfficio()", "boostOffForOffice()"},
		{"settings.go", "func setPaused(", "provaFermaPerSpento()", "updateSettings("},
	}
	for _, c := range casi {
		p := corpo(leggi(c.file), c.fn)
		a, b := strings.Index(p, c.ferma), strings.Index(p, c.dopo)
		if a < 0 || b < 0 || a > b {
			t.Errorf("%s %s: %s deve venire prima di %s", c.file, c.fn, c.ferma, c.dopo)
		}
	}
	// boostOnOK: in Ufficio rifiuta (prima di accendere)
	on := corpo(leggi("boost.go"), "func boostOnOpt(")
	a, b := strings.Index(on, "if ufficio {"), strings.Index(on, "s.On = true")
	if a < 0 || b < 0 || a > b {
		t.Error("boostOnOK: manca il controllo di Ufficio prima di accendere")
	}
	// la misura fermata non dà risultato
	fm := corpo(leggi("boost.go"), "func fpsMeasureCtx(")
	if !strings.Contains(fm, "context.WithTimeout(parent,") || strings.Count(fm, "return nil, errMisuraFermata") < 2 {
		t.Error("fpsMeasureCtx: la misura non si ferma con il test")
	}
}
