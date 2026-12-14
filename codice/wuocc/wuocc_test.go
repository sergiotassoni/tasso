package wuocc

import (
	"testing"
	"time"
)

func cam(m map[uint32]time.Duration) Campione { return Campione{CPU: m, Misurabile: true} }

func TestOccupato(t *testing.T) {
	ms := time.Millisecond
	casi := []struct {
		nome        string
		prima, dopo Campione
		riavvio     bool
		want        string
	}{
		{"nessun processo", cam(nil), cam(nil), false, Libero},
		{"riavvio in attesa vince", cam(nil), cam(nil), true, Riavvio},
		{"TiWorker fermo", cam(map[uint32]time.Duration{10: 5000 * ms}), cam(map[uint32]time.Duration{10: 5010 * ms}), false, Libero},
		{"TiWorker lavora", cam(map[uint32]time.Duration{10: 5000 * ms}), cam(map[uint32]time.Duration{10: 5400 * ms}), false, Lavora},
		{"due processi poco a testa ma insieme sopra", cam(map[uint32]time.Duration{1: 0, 2: 0}), cam(map[uint32]time.Duration{1: 60 * ms, 2: 60 * ms}), false, Lavora},
		{"nato durante il campione", cam(nil), cam(map[uint32]time.Duration{7: 300 * ms}), false, Lavora},
		{"non misurabile: prudenza", Campione{CPU: map[uint32]time.Duration{1: 0}}, Campione{CPU: map[uint32]time.Duration{1: 0}}, false, Lavora},
		{"pid riusato con meno tempo", cam(map[uint32]time.Duration{3: 9000 * ms}), cam(map[uint32]time.Duration{3: 10 * ms}), false, Libero},
	}
	for _, c := range casi {
		if g := Occupato(c.prima, c.dopo, 2*time.Second, c.riavvio); g != c.want {
			t.Errorf("%s: %q, voglio %q", c.nome, g, c.want)
		}
	}
}

func TestAspettaLibero(t *testing.T) {
	// si libera al terzo controllo
	n, dormito := 0, time.Duration(0)
	m := AspettaLibero(func() string {
		n++
		if n >= 3 {
			return Libero
		}
		return Lavora
	}, func(d time.Duration) { dormito += d }, nil, 2*time.Minute, 10*time.Second)
	if m != Libero || dormito != 20*time.Second {
		t.Fatalf("%q dopo %v", m, dormito)
	}
	// sempre occupato: al massimo 2 minuti
	dormito = 0
	m = AspettaLibero(func() string { return Lavora }, func(d time.Duration) { dormito += d }, nil, 2*time.Minute, 10*time.Second)
	if m != Lavora || dormito != 2*time.Minute {
		t.Fatalf("%q dopo %v", m, dormito)
	}
	// riavvio: non aspetta
	dormito = 0
	m = AspettaLibero(func() string { return Riavvio }, func(d time.Duration) { dormito += d }, nil, 2*time.Minute, 10*time.Second)
	if m != Riavvio || dormito != 0 {
		t.Fatalf("%q dopo %v", m, dormito)
	}
	// fermato dall'utente
	dormito = 0
	m = AspettaLibero(func() string { return Lavora }, func(d time.Duration) { dormito += d }, func() bool { return dormito >= 30*time.Second }, 2*time.Minute, 10*time.Second)
	if m != Lavora || dormito != 30*time.Second {
		t.Fatalf("stop: %q dopo %v", m, dormito)
	}
}

// Collaudo 3.3.2 (D5): con passo 0 o negativo non gira per sempre (passo minimo di 1 secondo).
func TestAspettaLiberoPassoZero(t *testing.T) {
	for _, passo := range []time.Duration{0, -time.Second} {
		var dormito time.Duration
		giri := 0
		m := AspettaLibero(func() string { giri++; return Lavora }, func(d time.Duration) { dormito += d }, nil, 10*time.Second, passo)
		if m != Lavora || giri > 20 || dormito != 10*time.Second {
			t.Fatalf("passo %v: m=%q giri=%d dormito=%v", passo, m, giri, dormito)
		}
	}
}
