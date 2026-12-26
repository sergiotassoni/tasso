package main

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

// 335: PC spento a metà di una modalità: alla riapertura il nome è quello vero.
func TestModoInterrotto(t *testing.T) {
	const k = `Software\Tasso\PrimaDelleModalita`
	appPrima := appDir
	appDir = t.TempDir()
	v0, ok0 := regDword(registry.CURRENT_USER, k, "Ok")
	defer func() {
		appDir = appPrima
		if ok0 {
			_ = setDword(registry.CURRENT_USER, k, "Ok", v0)
		} else {
			regDel(registry.CURRENT_USER, k, "Ok")
		}
	}()
	for _, c := range []struct {
		cur, arrivo string
		salvato     bool
		vuole       string
	}{
		{"normale", "gaming", true, "gaming"},   // Windows stava già cambiando
		{"normale", "gaming", false, "normale"}, // niente ancora cambiato: il "com'era" si salva la prossima volta
		{"gaming", "normale", true, "gaming"},   // rimesso a metà: Normale si può ripremere
		{"gaming", "normale", false, "normale"}, // rimesso tutto
		{"gaming", "film", true, "film"},
		{"film", "", true, "film"},
		{"film", "inventata", true, "film"},
	} {
		conSettings(t, func(x *Settings) { x.Mode, x.ModoInArrivo, x.ModeBeforeGame = c.cur, c.arrivo, "normale" })
		var v uint32
		if c.salvato {
			v = 1
		}
		_ = setDword(registry.CURRENT_USER, k, "Ok", v)
		modoInterrotto()
		if x := impostazioniOra(); x.Mode != c.vuole || x.ModoInArrivo != "" || x.ModeBeforeGame != "normale" {
			t.Errorf("%+v: %q %q", c, x.Mode, x.ModoInArrivo)
		}
	}
	// 351: stava tornando quella di prima della partita (o del Boost): resta il nome vecchio, così Tasso finisce
	b := conBoostVuoto(t, false)
	_ = setDword(registry.CURRENT_USER, k, "Ok", 1)
	for _, c := range [][3]string{{"film", "", "gaming"}, {"", "film", "gaming"}, {"normale", "normale", "film"}} { // partita, Boost, atteso
		conSettings(t, func(x *Settings) { x.Mode, x.ModoInArrivo, x.ModeBeforeGame = "gaming", "film", c[0] })
		bMu.Lock()
		b.PrevMode = c[1]
		bMu.Unlock()
		modoInterrotto()
		if x := impostazioniOra(); x.Mode != c[2] || x.ModoInArrivo != "" {
			t.Errorf("%v: %q %q", c, x.Mode, x.ModoInArrivo)
		}
	}
}
