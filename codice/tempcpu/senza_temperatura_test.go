package tempcpu

import (
	"testing"
	"time"
)

// 3.3.4 (controllo finale): se riaprendo HWiNFO la temperatura non arriva, dopo AutoMaxFallimenti volte Tasso smette
// di chiuderlo e riaprirlo ogni ora; un tocco o la temperatura che torna lo fanno riprendere.
func TestAutoSenzaTemperaturaSiFerma(t *testing.T) {
	var g Guardiano
	f, o := nuovoFinto(), nuovoOrologio()
	controlla(t, g.Esegui(casoChiuso(), f.passi(), o.ora), AutoAvviato)
	for i := 0; i < AutoMaxFallimenti; i++ {
		g.SenzaTemperatura()
	}
	c := casoAcceso(true)
	o.avanti(13 * time.Hour)
	controlla(t, g.Esegui(c, f.passi(), o.ora), AutoFallimenti)
	g.Tocco()
	controlla(t, g.Esegui(c, f.passi(), o.ora), AutoRiavviato)
}
