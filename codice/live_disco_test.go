package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// giro 3 (G3-06): lo spazio libero dal vivo riprova dopo un errore e dopo un panic.
func TestLiveDiscoRiprova(t *testing.T) {
	ora := time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)
	buona := liveDiscoLettura{100, 500, true}
	d := liveDiscoDopo(liveDiscoLettura{}, 100, 500, true, ora)
	if d.l != buona || !d.at.Equal(ora) {
		t.Errorf("lettura buona: %+v", d)
	}
	d = liveDiscoDopo(buona, 0, 0, false, ora)
	if d.l != buona {
		t.Errorf("dopo un errore deve restare l'ultima lettura buona: %+v", d.l)
	}
	if prossima := d.at.Add(5 * time.Second); !prossima.After(ora) || prossima.Sub(ora) > 2*time.Second {
		t.Errorf("dopo un errore si riprova entro 2 s, non %v", prossima.Sub(ora))
	}
	if d := liveDiscoDopo(liveDiscoLettura{}, 5, 0, true, ora); d.l.ok {
		t.Error("totale 0 non è una lettura buona")
	}
	src, err := os.ReadFile("live.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "func liveDisco()")
	if i < 0 {
		t.Fatal("liveDisco non trovata")
	}
	f := s[i:]
	f = f[:strings.Index(f, "\n}\n")]
	// il flag torna giù anche se la lettura va in panic: il defer che lo rimette è registrato PRIMA
	// di guard (i defer girano al contrario: guard ferma il panic, poi il flag torna giù)
	a, b := strings.Index(f, "liveDiscoInCors, liveDiscoAt = false, liveDiscoRiprova(time.Now())"), strings.Index(f, `defer guard("live.go:liveDisco")`)
	if a < 0 || b < 0 || a > b {
		t.Error("liveDisco: il flag non torna giù dopo un panic")
	}
}
