package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tasso/modipc"
)

// 336: il Profilo gioco acceso durante una partita non salva come "prima" la modalità della partita.
func TestGiro13ProfiloDuranteLaPartita(t *testing.T) {
	mano, tgt := modoMano.Load(), gameTarget.Load()
	defer func() {
		modoMano.Store(mano)
		if s, ok := tgt.(string); ok {
			gameTarget.Store(s)
		} else {
			gameTarget.Store("")
		}
	}()
	gameTarget.Store("")
	for _, c := range []struct {
		cur, prima, saved string
		mano              bool
		vuole             string
	}{
		{"gaming", "film", "gaming", false, "film"},
		{"fps", "normale", "fps", false, "normale"},
		{"gaming", "", "", false, "gaming"},                      // nessuna partita: Gaming è la tua
		{"silenzioso", "normale", "gaming", false, "silenzioso"}, // cambiata da te
		{"gaming", "normale", "fps", true, "gaming"},             // Gaming scelta a mano durante la partita con FPS
	} {
		modoMano.Store(c.mano)
		if r := modoSenzaPartita(c.cur, c.prima, c.saved); r != c.vuole {
			t.Errorf("%+v: %s", c, r)
		}
	}
}

// 339: spegnendo il Profilo gioco con il Boost acceso, la modalità di prima passa al Boost.
func TestGiro13ProfiloSpentoColBoost(t *testing.T) {
	s := conBoostVuoto(t, true)
	p := &gameProfile{On: true, Mode: "gaming", PrevMode: "normale"}
	conSettings(t, func(x *Settings) { x.Mode, x.GameProfile = "gaming", p })
	msgs, _ := profileOffEsito(p)
	bMu.Lock()
	prev := s.PrevMode
	bMu.Unlock()
	if prev != "normale" || impostazioniOra().Mode != "gaming" || !strings.Contains(strings.Join(msgs, " "), "finché è acceso il Boost") {
		t.Errorf("%q %q %v", prev, impostazioniOra().Mode, msgs)
	}
	time.Sleep(300 * time.Millisecond)
}

// Dubbio nato dal 312: scelta un'altra modalità mentre il Boost aspettava, il Boost non si accende sopra.
func TestGiro13BoostNonSopraLaScelta(t *testing.T) {
	s := conBoostVuoto(t, false)
	conSettings(t, func(x *Settings) { x.Mode, x.Paused, x.Profile = "normale", false, "" })
	modeMu.Lock()
	var msgs []string
	ok, fatto := true, make(chan bool)
	go func() { msgs, ok = boostOnOpt(false); close(fatto) }()
	time.Sleep(300 * time.Millisecond)
	modoScelte.Add(1)
	modeMu.Unlock()
	select {
	case <-fatto:
	case <-time.After(10 * time.Second):
		t.Fatal("non finisce")
	}
	bMu.Lock()
	acceso := s.On
	bMu.Unlock()
	if ok || acceso || len(msgs) != 1 || msgs[0] != modipc.MsgInCorso {
		t.Errorf("%v %v %v", ok, acceso, msgs)
	}
}

// 337: con la riunione accesa sopra Film o Gaming la foto di com'era resta quella giusta.
func TestGiro13FotoConRiunione(t *testing.T) {
	appPrima := appDir
	appDir = t.TempDir()
	defer func() { appDir = appPrima }()
	conSettings(t, func(x *Settings) { x.Paused, x.Mode = false, "film" })
	f := filepath.Join(officeDir(), "riunione-"+sidOtt()+".json")
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	foto := func(v string) string {
		return `{"reg":[{"path":"HKCU:\\` + strings.ReplaceAll(chiaveToastOtt, `\`, `\\`) + `","name":"ToastEnabled","exists":true,"value":` + v + `,"kind":"DWord"}]}`
	}
	defer os.Remove(f)
	for _, c := range [][3]string{{"0", "1", "1"}, {"1", "0", "1"}, {"0", "0", "0"}} { // prima della riunione, nella foto, atteso
		if err := os.WriteFile(f, []byte(`{"toast":"`+c[0]+`","plan":"","planTasso":""}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := comEraRiunione(); !ok {
			t.Fatal("file della riunione non letto")
		}
		if r := fotoConPrimaVera(foto(c[1])); !strings.Contains(r, `"value":`+c[2]) {
			t.Errorf("%v: %s", c, r)
		}
	}
}

// 350: lo stesso con il profilo in FPS competitivo: spento il Boost, torna la modalità di prima.
func TestFinaleProfiloFpsColBoost(t *testing.T) {
	s := conBoostVuoto(t, true)
	p := &gameProfile{On: true, Mode: "fps", PrevMode: "normale"}
	conSettings(t, func(x *Settings) { x.Mode, x.GameTarget, x.ModeBeforeGame, x.GameProfile = "fps", "", "", p })
	profileOffEsito(p)
	bMu.Lock()
	prev := s.PrevMode
	bMu.Unlock()
	if x := impostazioniOra(); prev != "normale" || !modipc.RimettiDopoBoost(x.Mode, x.GameTarget, prev, false) {
		t.Errorf("%q %q %q", prev, x.Mode, x.GameTarget)
	}
	time.Sleep(300 * time.Millisecond)
}

// 352: partita notata proprio mentre si accende il profilo: alla fine resta la modalità del profilo.
func TestFinaleProfiloEPartita(t *testing.T) {
	for _, c := range [][5]string{ // prima, target, profilo, attesi
		{"normale", "gaming", "gaming", "", ""}, {"normale", "fps", "gaming", "gaming", "fps"},
		{"gaming", "fps", "fps", "", ""}, {"", "x", "gaming", "", "x"},
	} {
		s := &Settings{ModeBeforeGame: c[0], GameTarget: c[1]}
		if profiloDopoModo(s, c[2]); s.ModeBeforeGame != c[3] || s.GameTarget != c[4] {
			t.Errorf("%v: %q %q", c, s.ModeBeforeGame, s.GameTarget)
		}
	}
}
