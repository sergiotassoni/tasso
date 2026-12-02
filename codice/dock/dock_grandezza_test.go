package dock

import "testing"

// Le cinque grandezze dell'isola restano salvate; una sconosciuta torna Automatica ("").
func TestGrandezzaIsola(t *testing.T) {
	for _, g := range []string{"", "auto", "piccola", "media", "grande", "moltoGrande"} {
		b := normalizzaBarra(Barra{Grandezza: g}, false)
		if b.Grandezza != g {
			t.Errorf("%q diventa %q", g, b.Grandezza)
		}
	}
	if b := normalizzaBarra(Barra{Grandezza: "enorme"}, false); b.Grandezza != "" {
		t.Errorf("sconosciuta: %q", b.Grandezza)
	}
}
