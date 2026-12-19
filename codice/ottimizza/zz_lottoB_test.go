package ottimizza

import (
	"fmt"
	"strings"
	"testing"
)

// G4-4 (3.3.3): quello che "Scheda video potente" scrive come com'era passa sempre Valida (anche con
// più di 500 giochi o un valore di prima troppo lungo).
func TestLottoB_G44_GPUComEraRileggibile(t *testing.T) {
	a, r, _, _ := ambienteFinto()
	a.PC.Giochi = nil
	for i := 0; i < 520; i++ {
		a.PC.Giochi = append(a.PC.Giochi, fmt.Sprintf(`C:\Giochi\g%d\gioco%d.exe`, i, i))
	}
	lungo := `C:\Giochi\lungo\lungo.exe`
	a.PC.Giochi = append([]string{lungo}, a.PC.Giochi...)
	r.metti(sz(HKCU, ChiaveGPU, lungo, "SwapEffectUpgradeEnable=1;"+strings.Repeat("X", 300)+";"))
	g := &gpuGest{}
	p, err := g.Prepara(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Messi) == 0 || len(p.Messi) > 500 {
		t.Fatalf("giochi preparati: %d", len(p.Messi))
	}
	if _, ok := g.Valida(p, true); !ok {
		t.Fatal("il com'era preparato non passa Valida: alla rilettura si perderebbe")
	}
}
