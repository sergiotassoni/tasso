//go:build windows

package main

import (
	"testing"
	"time"
)

// 3.3.4: l'isola si apre prima se il mouse ci si ferma sopra; chi ci passa di corsa non la apre.
func TestDockSopraPronto(t *testing.T) {
	for _, c := range []struct {
		ms    int
		mosso int32
		apre  bool
	}{{0, 0, false}, {25, 0, false}, {50, 0, false}, {75, 0, false}, {90, 0, true}, {90, 3, true}, {90, 4, false}, {175, 40, false}, {200, 40, true}} {
		if got := dockSopraPronto(time.Duration(c.ms)*time.Millisecond, c.mosso); got != c.apre {
			t.Errorf("%d ms, %d px: apre %v, volevo %v", c.ms, c.mosso, got, c.apre)
		}
	}
}
