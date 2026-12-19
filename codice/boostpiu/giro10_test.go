package boostpiu

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Giro 10 (G10-04): durante il Test Boost i pulsanti rispondono "Aspetta…"; finito il test, liberi.
func TestG10ProvaBlocca(t *testing.T) {
	if ProvaBlocca(true) != MsgProvaInCorso || ProvaBlocca(false) != "" {
		t.Fatal("ProvaBlocca")
	}
}

// Giro 10 (G10-04): tutte le combinazioni. SENZA: valida solo con il Boost spento del tutto; CON: valida
// solo con il Boost acceso a mano (il Boost automatico da solo non basta: durante il test salta il gioco).
func TestG10ProvaToccata(t *testing.T) {
	casi := []struct {
		con, mano, partita, toccata bool
	}{
		{false, false, false, false},
		{false, true, false, true}, // acceso durante la misura SENZA
		{false, false, true, true}, // Boost automatico partito durante la misura SENZA
		{false, true, true, true},
		{true, true, false, false}, // CON: acceso dal test, come deve
		{true, true, true, false},
		{true, false, false, true}, // spento durante la misura CON (Rimetti tutto com'era, Ufficio…)
		{true, false, true, true},
	}
	for _, c := range casi {
		if got := ProvaToccata(c.con, c.mano, c.partita); got != c.toccata {
			t.Errorf("con=%v mano=%v partita=%v: %v, atteso %v", c.con, c.mano, c.partita, got, c.toccata)
		}
	}
}

// Giro 10 (G10-04), caccia ai fratelli: ogni pulsante che accende o spegne il Boost a mano (finestra,
// menu dell'icona, isola, "Boost e gioca", telefono = dockBoostCambia) chiede prima boostProvaBlocca.
// Il Test Boost ricontrolla il Boost dopo ogni misura (provaToccata) per tutto il resto (Rimetti tutto
// com'era, Ufficio, Togli Tasso).
func TestG10PulsantiBloccati(t *testing.T) {
	leggi := func(f string) string {
		b, err := os.ReadFile(filepath.Join("..", f))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// pezzo: il codice da "inizio" in poi; dentro, boostProvaBlocca deve venire prima della chiamata
	pezzo := func(s, inizio string) string {
		i := strings.Index(s, inizio)
		if i < 0 {
			t.Fatalf("non trovo %q", inizio)
		}
		return s[i:]
	}
	casi := []struct{ file, inizio, chiamata string }{
		{"boost.go", `w.Bind("goBoostAll"`, "boostOnOK()"},
		{"boost.go", `w.Bind("goBoostAllOff"`, "boostOff(true)"},
		{"tray.go", "case cmd == tmBoost:", "boostOnOK()"},
		{"tray.go", "case cmd == tmRimetti:", "boostOff(true)"},
		{"dock_dati.go", "func dockBoostCambia()", "boostOff(true)"},
		{"dock_dati.go", `case "boostGioca":`, "boostOnOK()"},
	}
	for _, c := range casi {
		p := pezzo(leggi(c.file), c.inizio)
		b, k := strings.Index(p, "boostProvaBlocca()"), strings.Index(p, c.chiamata)
		if b < 0 || k < 0 || b > k {
			t.Errorf("%s %s: %s senza boostProvaBlocca prima", c.file, c.inizio, c.chiamata)
		}
	}
	tel := leggi("telecomando_windows.go")
	if !strings.Contains(tel, "telecomando.EsitoBoost(dockBoostCambia())") {
		t.Error("il telefono non passa più da dockBoostCambia")
	}
	pr := leggi("boost_prova.go")
	// 3.3.3 (P24): i 4 giri sono un ciclo: dopo ogni misura si ricontrolla il Boost (con o senza)
	if strings.Count(pr, "if provaToccata(g.con)") != 1 {
		t.Error("il Test Boost non ricontrolla il Boost dopo ogni misura")
	}
}

// Giro 10 (osservazione della squadra): misure rovinate (NaN, infinito) non danno un giudizio.
func TestG10GiudizioMisureRovinate(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, c := range [][2]float64{{100, v}, {v, 100}, {v, v}} {
			if tipo, fr := Giudizio(Misura{Avg: c[0]}, Misura{Avg: c[1]}, 144); tipo != "" || fr != "" {
				t.Errorf("%v -> %v: %q %q", c[0], c[1], tipo, fr)
			}
			if p := Percentuale(c[0], c[1]); p != 0 {
				t.Errorf("Percentuale(%v, %v) = %v", c[0], c[1], p)
			}
		}
	}
	if tipo, _ := Giudizio(Misura{Avg: 100}, Misura{Avg: 111}, 144); tipo != GiudizioAiuta { // controprova: una misura vera
		t.Fatal("misura vera senza giudizio")
	}
}
