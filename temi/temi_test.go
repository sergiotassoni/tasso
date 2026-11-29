package temi

import (
	"math"
	"strconv"
	"testing"
)

func lum(h string) float64 {
	c := [3]float64{}
	for i := 0; i < 3; i++ {
		v, _ := strconv.ParseUint(h[1+2*i:3+2*i], 16, 8)
		x := float64(v) / 255
		if x <= 0.03928 {
			c[i] = x / 12.92
		} else {
			c[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

func contrasto(a, b string) float64 {
	x, y := lum(a), lum(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

func TestSeiTemiConContrasto(t *testing.T) {
	tt := Tutti()
	attesi := []string{"tasso", "viola", "nero", "azzurro", "bianco", "grigio"}
	if len(tt) != 6 {
		t.Fatalf("temi: %d", len(tt))
	}
	for i, x := range tt {
		if x.ID != attesi[i] {
			t.Fatalf("tema %d: %s", i, x.ID)
		}
		for _, fg := range []string{"text", "muted", "soft", "acc", "brand", "ok", "info", "warn", "rec"} {
			for _, bg := range []string{"bg", "side", "panel", "panel2"} {
				if r := contrasto(x.Colori[fg], x.Colori[bg]); r < 4.5 {
					t.Errorf("%s: %s su %s = %.2f", x.ID, fg, bg, r)
				}
			}
		}
		if r := contrasto(x.Colori["onacc"], x.Colori["acc"]); r < 4.5 {
			t.Errorf("%s: onacc su acc = %.2f", x.ID, r)
		}
	}
	if !Valido(Base) || Valido("lava") {
		t.Fatal("Valido")
	}
}
