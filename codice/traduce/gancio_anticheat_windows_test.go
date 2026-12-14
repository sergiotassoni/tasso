package traduce

import "testing"

// 3.3.1 (fin331-09): a traduzione spenta, nei giochi con anti-cheat niente gancio della tastiera.
func TestNienteGancioNeiGiochiConAntiCheat(t *testing.T) {
	for _, c := range []struct {
		gioco, antiCheat, soloTasto bool
		want                        int
	}{
		{false, false, false, 0},
		{false, true, true, 0},
		{true, false, true, 1}, // gioco senza anti-cheat: gancio
		{true, true, false, 1}, // traduzione accesa: gancio come prima
		{true, true, true, 2},  // anti-cheat e traduzione spenta: tasto rapido normale, niente gancio
	} {
		if g := statoGancio(c.gioco, c.antiCheat, c.soloTasto); g != c.want {
			t.Errorf("statoGancio(%v, %v, %v) = %d, voluto %d", c.gioco, c.antiCheat, c.soloTasto, g, c.want)
		}
	}
}
