package traduce

import "testing"

func TestClassificaScritta(t *testing.T) {
	w, h := 1280, 720
	bl := []Blocco{
		{Testo: "Brodie: No no no! Raffs is still in there!", X: 486, Y: 635, W: 308, H: 14, Em: 16},
		{Testo: "Items can be thrown at enemies or used to distract them.", X: 100, Y: 300, W: 420, H: 16, Em: 16},
		{Testo: "Options", X: 600, Y: 330, W: 80, H: 20, Em: 20},
		{Testo: "AMMO 30", X: 1180, Y: 680, W: 70, H: 14, Em: 14},
		{Testo: "SETTINGS", X: 560, Y: 80, W: 160, H: 34, Em: 34},
	}
	attesi := []tipoScritta{tipoSottotitolo, tipoDialogo, tipoMenu, tipoHUD, tipoTitolo}
	for i, b := range bl {
		if got := classificaScritta(b, bl, w, h); got != attesi[i] {
			t.Errorf("%q: %v, atteso %v", b.Testo, got, attesi[i])
		}
	}
	o := ordineTraduzione(bl, w, h)
	if o[0] != 0 || o[1] != 1 || o[2] != 4 || o[len(o)-1] != 3 {
		t.Errorf("ordine %v", o)
	}
}
