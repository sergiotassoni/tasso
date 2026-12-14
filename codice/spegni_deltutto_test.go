package main

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

// Richiesta di Sergio (12/12): "Spegni del tutto il PC" dalla guida delle periferiche (codice 10).
func TestAssemblaggioSpegniDelTutto(t *testing.T) {
	type giro struct {
		chiamate [][]string
		armato   time.Duration
		uscito   bool
	}
	deps := func(g *giro, codici []int, esciErr error) fineDeps {
		return fineDeps{
			shutdown: func(a ...string) int {
				g.chiamate = append(g.chiamate, a)
				c := codici[0]
				if len(codici) > 1 {
					codici = codici[1:]
				}
				return c
			},
			puoSpegnere: func() bool { return true },
			arma:        func(d time.Duration) { g.armato = d },
			esci:        func() error { g.uscito = true; return esciErr },
		}
	}
	no, si := func() bool { return false }, func() bool { return true }

	// senza conferma: niente di niente
	for _, c := range []string{"", "si", "Conferma", "conferma "} {
		g := &giro{}
		if r := spegniDelTuttoCon(c, no, no, deps(g, []int{0}, nil)); r != "no" || len(g.chiamate) > 0 || g.uscito {
			t.Fatalf("conferma %q: %q %+v", c, r, g)
		}
	}
	// Tasso al lavoro (pulizia, aggiornamenti…) o Boost acceso: lo dice e non spegne
	g := &giro{}
	if r := spegniDelTuttoCon("conferma", si, no, deps(g, []int{0}, nil)); r != "Tasso sta lavorando: riprova quando ha finito." || len(g.chiamate) > 0 || g.uscito {
		t.Fatalf("occupato: %q %+v", r, g)
	}
	g = &giro{}
	if r := spegniDelTuttoCon("conferma", no, si, deps(g, []int{0}, nil)); r != msgSpegniBoost || len(g.chiamate) > 0 || g.uscito {
		t.Fatalf("boost: %q %+v", r, g)
	}
	// tutto libero: spegnimento COMPLETO (/s senza /hybrid = senza avvio rapido), subito, con la riserva di
	// Tasso. Correzioni-2: solo argomenti documentati da Microsoft (niente "/full", né "/hybrid").
	g = &giro{}
	if r := spegniDelTuttoCon("conferma", no, no, deps(g, []int{0}, nil)); r != "ok" || !reflect.DeepEqual(g.chiamate, [][]string{{"/s", "/t", "0"}}) || g.armato != riservaSecondi*time.Second || g.uscito {
		t.Fatalf("ok: %q %+v", r, g)
	}
	documentati := map[string]bool{"/s": true, "/t": true, "0": true}
	for _, a := range argsSpegniDelTutto {
		if !documentati[a] {
			t.Fatalf("argomento di shutdown.exe non documentato o con avvio rapido: %q", a)
		}
	}
	// c'era già uno spegnimento programmato (1190): /a e riprova
	g = &giro{}
	if r := spegniDelTuttoCon("conferma", no, no, deps(g, []int{1190, 0, 0}, nil)); r != "ok" || len(g.chiamate) != 3 || g.chiamate[1][0] != "/a" {
		t.Fatalf("riprova: %q %+v", r, g)
	}
	// shutdown.exe rifiuta: ExitWindowsEx; se anche quello rifiuta, si dice il vero
	g = &giro{}
	if r := spegniDelTuttoCon("conferma", no, no, deps(g, []int{5}, nil)); r != "ok" || !g.uscito {
		t.Fatalf("riserva: %q %+v", r, g)
	}
	g = &giro{}
	if r := spegniDelTuttoCon("conferma", no, no, deps(g, []int{5}, errors.New("negato"))); r != msgSpegniNonVa {
		t.Fatalf("rifiutato: %q %+v", r, g)
	}
}

// Correzioni-5 (finale-5 sicurezza-B SB5-01): "Spegni del tutto" non parte mentre una modalità cambia (a mano,
// dal Boost, dalla modalità gioco automatica) o la Modalità riunione parte o si spegne.
func TestSpegniDelTuttoModalitaInCorso(t *testing.T) {
	if modoLavora() {
		t.Fatal("all'inizio nessuna modalità in corso")
	}
	spento := 0
	d := fineDeps{
		shutdown:    func(a ...string) int { spento++; return 0 },
		puoSpegnere: func() bool { return true },
		arma:        func(time.Duration) {},
		esci:        func() error { spento++; return nil },
	}
	no := func() bool { return false }
	prova := func(caso string) {
		t.Helper()
		if !modoLavora() {
			t.Errorf("%s: deve contare come lavoro in corso", caso)
		}
		if r := spegniDelTuttoCon("conferma", modoLavora, no, d); r != "Tasso sta lavorando: riprova quando ha finito." || spento != 0 {
			t.Errorf("%s: %q, spegnimenti %d", caso, r, spento)
		}
	}
	modoCorsoMu.Lock()
	modoCorso = "gaming"
	modoCorsoMu.Unlock()
	prova("modalità scelta a mano")
	modoCorsoMu.Lock()
	modoCorso = ""
	modoCorsoMu.Unlock()
	if !riunioneModo.RiunioneInizia() {
		t.Fatal("guardia occupata")
	}
	prova("Modalità riunione che parte")
	riunioneModo.RiunioneFine()
	riunioneModo.ModoInizia()
	prova("script di una modalità")
	riunioneModo.ModoFine()
	modeMu.Lock()
	prova("modeMu preso (Boost, modalità gioco automatica, Prestazioni)")
	modeMu.Unlock()
	if modoLavora() {
		t.Error("finito tutto: libero")
	}
}
