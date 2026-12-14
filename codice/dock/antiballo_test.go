package dock

import (
	"testing"
	"time"
)

func TestAntiballo(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	A, B, C := [2]float64{300, 400}, [2]float64{320, 380}, [2]float64{300, 600}
	var b Antiballo
	// apri e chiudi veloce: passa tutto
	for i, x := range [][2]float64{A, C, A} {
		if g := b.Misura(x, ms(i*200)); g != x {
			t.Fatalf("apri e chiudi %d: %v", i, g)
		}
	}
	// ballo: A, B, A, B entro 2 s → la più grande (larghezza di B, altezza di A)
	b = Antiballo{}
	want := [2]float64{320, 400}
	got := []([2]float64){b.Misura(A, ms(0)), b.Misura(B, ms(300)), b.Misura(A, ms(600)), b.Misura(B, ms(900))}
	if got[0] != A || got[1] != B || got[2] != A || got[3] != want {
		t.Fatalf("ballo: %v", got)
	}
	// continua a ballare: resta la più grande
	if g := b.Misura(A, ms(1200)); g != want {
		t.Fatalf("continua: %v", g)
	}
	if g := b.Misura(want, ms(1300)); g != want {
		t.Fatalf("la misura tenuta: %v", g)
	}
	// una misura vera diversa passa subito
	if g := b.Misura(C, ms(1500)); g != C {
		t.Fatalf("misura nuova: %v", g)
	}
	// misure lente (più di 2 s tra una e l'altra): niente freno
	b = Antiballo{}
	for i, x := range [][2]float64{A, B, A, B, A} {
		if g := b.Misura(x, ms(i*2100)); g != x {
			t.Fatalf("lente %d: %v", i, g)
		}
	}
	// finito il ballo da più di 2 s, A torna a passare
	b = Antiballo{}
	b.Misura(A, ms(0))
	b.Misura(B, ms(100))
	b.Misura(A, ms(200))
	b.Misura(B, ms(300))
	if g := b.Misura(A, ms(5000)); g != A {
		t.Fatalf("dopo il ballo: %v", g)
	}
}
