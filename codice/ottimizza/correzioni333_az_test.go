package ottimizza

// 3.3.3: prove della caccia A-Z (AZ2, Ottimizza tutto).

import (
	"strings"
	"testing"
)

type regRompi struct {
	*regFinto
	scritte map[string]int
}

func (r *regRompi) Scrivi(v Valore) error {
	r.scritte[v.Nome]++
	if v.Nome == "ActiveHoursEnd" || (v.Nome == "ActiveHoursStart" && r.scritte[v.Nome] > 1) {
		return errAz
	}
	return r.regFinto.Scrivi(v)
}

var errAz = &erroreAz{}

type erroreAz struct{}

func (*erroreAz) Error() string { return "accesso negato" }

// AZ-1: Applica fallisce a metà e il rimetti non riesce: l'esito dice "è rimasta com'era", ma il
// valore di Tasso resta (la voce è "incorso").
func TestAnnullaNonRiuscitoNonDiceComEra(t *testing.T) {
	a, r, _, _ := ambienteFinto()
	rr := &regRompi{regFinto: r, scritte: map[string]int{}}
	a.Reg = rr
	r.metti(dw(HKLM, kAggUX, "ActiveHoursStart", 10))
	st := &Stato{}
	m, _ := Trova("orari")
	e := Esegui(m, a, st, func(*Stato) error { return nil })
	v, _ := r.Leggi(HKLM, kAggUX, "ActiveHoursStart")
	t.Logf("esito=%s motivo=%q  ActiveHoursStart ora=%d (prima 8? messo %d)  voce=%s", e.Stato, e.Motivo, v.Num, OrariInizio, st.Voce("orari").Stato)
	if st.Voce("orari").Attiva() && strings.Contains(e.Motivo, "rimasta com'era") {
		t.Errorf("FRASE FALSA: %q ma la voce è ancora attiva (cambio di Tasso rimasto)", e.Motivo)
	}
}

// AZ-2: giro interrotto a metà di Applica (voce "incorso", solo un valore su 3 scritto):
// "Rimetti" rimette quello scritto ma dice "L'avevi già cambiata tu".
func TestRimettiGiroInterrottoNonDiceLasciata(t *testing.T) {
	a, r, _, s := ambienteFinto()
	_ = s
	st := &Stato{}
	m, _ := Trova("mouse")
	p, err := m.G.Prepara(a)
	if err != nil {
		t.Fatal(err)
	}
	st.Metti(Voce{ID: "mouse", Stato: VoceInCorso, Prima: p})
	// Tasso si spegne dopo il primo valore
	_ = r.Scrivi(p.Messi[0])
	e := Rimetti("mouse", a, st, func(*Stato) error { return nil })
	v, _ := r.Leggi(HKCU, chiaveMouse, "MouseSpeed")
	t.Logf("esito=%s motivo=%q MouseSpeed=%q", e.Stato, e.Motivo, v.Testo)
	if e.Motivo == MsgLasciata {
		t.Errorf("FRASE FALSA: %q ma l'utente non ha cambiato niente (giro interrotto)", e.Motivo)
	}
}

// AZ-3: foto di com'era fatta dopo Ottimizza su un Ryzen X3D: PianoVero non riconosce x3d/x3dpiano.
func TestPianoVeroRyzenX3D(t *testing.T) {
	st := &Stato{}
	st.Metti(Voce{ID: "piano", Stato: VoceFatta, Prima: Precedente{Extra: map[string]string{"modo": "x3dpiano", "prima": PianoPrestazioni, "messo": PianoBilanciato}}})
	att, _ := PianoVero(st, PianoBilanciato, OverlayNessuno)
	if att != PianoPrestazioni {
		t.Errorf("x3dpiano: attivo nella foto %s, dovrebbe essere %s (quello di prima)", att, PianoPrestazioni)
	}
	st2 := &Stato{}
	st2.Metti(Voce{ID: "piano", Stato: VoceFatta, Prima: Precedente{Extra: map[string]string{"modo": "x3d", "prima": OverlayNessuno, "messo": OverlayMigliori}}})
	_, ov := PianoVero(st2, PianoBilanciato, OverlayMigliori)
	if ov != OverlayNessuno {
		t.Errorf("x3d: modalità nella foto %s, dovrebbe essere %s", ov, OverlayNessuno)
	}
}

// AZ-4: in Gaming "piano" mette Prestazioni elevate PRIMA di "usb": la voce usb (che dovrebbe andare nel
// piano dell'utente) finisce nel piano di Tasso. Dopo "Rimetti" del solo piano, usb resta "Cambiato" ma
// nel piano acceso (quello dell'utente) le porte USB si addormentano come prima.
func TestUsbNelPianoDellUtente(t *testing.T) {
	a, _, e, _ := ambienteFinto()
	st := &Stato{}
	salva := func(*Stato) error { return nil }
	for _, m := range Elenco(ModoGioco) {
		if m.ID == "piano" || m.ID == "usb" {
			t.Logf("%s: %+v", m.ID, Esegui(m, a, st, salva))
		}
	}
	t.Logf("usb salvata nel piano %s (Bilanciato=%s)", st.Voce("usb").Prima.Extra["piano"], PianoBilanciato)
	Rimetti("piano", a, st, salva)
	ac := e.val[e.attivo+GruppoUSB+ImpUSBSospensione][0]
	t.Logf("dopo Rimetti piano: attivo=%s USB AC=%d, voce usb=%s", e.attivo, ac, st.Voce("usb").Stato)
	if st.Voce("usb").Attiva() && ac != 0 {
		t.Errorf("STATO CHE MENTE: usb 'Cambiato' ma nel piano acceso USB AC=%d", ac)
	}
}
